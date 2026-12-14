package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"nebula/internal/cleanup"
	"nebula/internal/lazy"
	orbitservice "orbit/pkg/service"
	vaultservice "vault/pkg/service"
)

var version = "0.1.0-dev"

type statusResponse struct {
	Supervisor string `json:"supervisor"`
	Orbit      string `json:"orbit"`
	Vault      string `json:"vault"`
	DataDir    string `json:"data_dir"`
}

func defaultDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".nebula"), nil
}

func loadOrCreateToken(dataDir string) (string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dataDir, "token")
	if raw, err := os.ReadFile(p); err == nil {
		if tok := strings.TrimSpace(string(raw)); tok != "" {
			return tok, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(buf)
	if err := os.WriteFile(p, []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	return tok, nil
}

func newRootCmd() *cobra.Command {
	var controlAddr string
	var dataDir string

	root := &cobra.Command{
		Use:   "nebula",
		Short: "Nebula — unified local cloud platform CLI",
	}
	root.PersistentFlags().StringVar(&controlAddr, "control-addr", "127.0.0.1:7400", "Nebula supervisor control address")
	root.PersistentFlags().StringVar(&dataDir, "data-dir", "", "Nebula data directory (default ~/.nebula)")

	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print the nebula version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "nebula %s\n", version)
		},
	})

	root.AddCommand(newUpCmd(&controlAddr, &dataDir))
	root.AddCommand(newStatusCmd(&controlAddr))
	root.AddCommand(newDownCmd(&controlAddr))
	root.AddCommand(newCleanCmd(&controlAddr, &dataDir))

	return root
}

func newUpCmd(controlAddr, dataDir *string) *cobra.Command {
	var orbitAddr string
	var vaultAddr string
	var uiAddr string
	var vaultIdle time.Duration
	var vaultOnly bool
	var noOrbit bool
	var noVault bool
	var noFrontend bool

	cmd := &cobra.Command{
		Use:   "up",
		Short: "Start the unified Nebula control plane (Orbit + lazy-start Vault + Dashboard)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if vaultOnly {
				noOrbit = true
			}
			dir := *dataDir
			if dir == "" {
				var err error
				dir, err = defaultDataDir()
				if err != nil {
					return err
				}
			}
			tok, err := loadOrCreateToken(dir)
			if err != nil {
				return err
			}

			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			orbitState := "disabled"
			var orbitSrv *http.Server
			var orbitCloser io.Closer

			if !noOrbit {
				oh, oc, err := orbitservice.Start(ctx, orbitservice.Config{
					DataDir: filepath.Join(dir, "orbit"),
					Token:   tok,
				})
				if err != nil {
					return fmt.Errorf("start orbit: %w", err)
				}
				orbitCloser = oc
				orbitState = "active"
				orbitSrv = &http.Server{Addr: orbitAddr, Handler: oh}
				ln, err := net.Listen("tcp", orbitAddr)
				if err != nil {
					_ = orbitCloser.Close()
					return fmt.Errorf("listen orbit %s: %w", orbitAddr, err)
				}
				go func() { _ = orbitSrv.Serve(ln) }()
			}

			var lazyVault *lazy.Handler
			var vaultSrv *http.Server
			if !noVault {
				lazyVault = lazy.New(vaultIdle, func() (http.Handler, io.Closer, error) {
					return vaultservice.Start(vaultservice.Config{
						DataDir:       filepath.Join(dir, "vault"),
						Token:         tok,
						MaxObjectSize: 512 * 1024 * 1024,
						MaxTotalBytes: 10 * 1024 * 1024 * 1024,
					})
				})
				vaultSrv = &http.Server{Addr: vaultAddr, Handler: lazyVault}
				vln, err := net.Listen("tcp", vaultAddr)
				if err != nil {
					if orbitSrv != nil {
						_ = orbitSrv.Close()
					}
					if orbitCloser != nil {
						_ = orbitCloser.Close()
					}
					return fmt.Errorf("listen vault %s: %w", vaultAddr, err)
				}
				go func() { _ = vaultSrv.Serve(vln) }()
			}

			var uiSrv *http.Server
			if !noFrontend {
				if distDir := findDashboardDist(); distDir != "" {
					uiMux := newUIHandler(distDir, orbitAddr, vaultAddr, !noOrbit, !noVault)
					uiSrv = &http.Server{Addr: uiAddr, Handler: uiMux}
					if uln, err := net.Listen("tcp", uiAddr); err == nil {
						go func() { _ = uiSrv.Serve(uln) }()
					} else {
						uiSrv = nil
					}
				}
			}

			ctrlMux := http.NewServeMux()
			ctrlMux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
				vState := "disabled"
				if lazyVault != nil {
					vState = lazyVault.State()
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(statusResponse{
					Supervisor: "running",
					Orbit:      orbitState,
					Vault:      vState,
					DataDir:    dir,
				})
			})
			ctrlMux.HandleFunc("/shutdown", func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
				w.WriteHeader(http.StatusAccepted)
				go stop()
			})

			ctrlSrv := &http.Server{Addr: *controlAddr, Handler: ctrlMux}
			cln, err := net.Listen("tcp", *controlAddr)
			if err != nil {
				if uiSrv != nil {
					_ = uiSrv.Close()
				}
				if vaultSrv != nil {
					_ = vaultSrv.Close()
				}
				if lazyVault != nil {
					_ = lazyVault.Close()
				}
				if orbitSrv != nil {
					_ = orbitSrv.Close()
				}
				if orbitCloser != nil {
					_ = orbitCloser.Close()
				}
				return fmt.Errorf("listen control %s: %w", *controlAddr, err)
			}
			go func() { _ = ctrlSrv.Serve(cln) }()

			fmt.Fprintf(cmd.OutOrStdout(), "Nebula is up (data: %s)\n", dir)
			if !noOrbit {
				fmt.Fprintf(cmd.OutOrStdout(), "  Orbit:     http://%s (active)\n", orbitAddr)
			}
			if !noVault {
				fmt.Fprintf(cmd.OutOrStdout(), "  Vault:     http://%s (sleeping — starts on first request, idle timeout %s)\n", vaultAddr, vaultIdle)
			}
			if uiSrv != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "  Dashboard: http://%s\n", uiAddr)
			} else if !noFrontend {
				fmt.Fprintln(cmd.OutOrStdout(), "  Dashboard: not started (run 'cd dashboard && npm run build' first)")
			}
			fmt.Fprintf(cmd.OutOrStdout(), "  Control:   http://%s\n", *controlAddr)

			<-ctx.Done()
			fmt.Fprintln(cmd.OutOrStdout(), "Shutting down Nebula...")
			shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = ctrlSrv.Shutdown(shutCtx)
			if uiSrv != nil {
				_ = uiSrv.Shutdown(shutCtx)
			}
			if vaultSrv != nil {
				_ = vaultSrv.Shutdown(shutCtx)
			}
			if lazyVault != nil {
				_ = lazyVault.Close()
			}
			if orbitSrv != nil {
				_ = orbitSrv.Shutdown(shutCtx)
			}
			if orbitCloser != nil {
				_ = orbitCloser.Close()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&orbitAddr, "orbit-addr", "127.0.0.1:7420", "Orbit listen address")
	cmd.Flags().StringVar(&vaultAddr, "vault-addr", "127.0.0.1:9000", "Vault listen address")
	cmd.Flags().StringVar(&uiAddr, "ui-addr", "127.0.0.1:3000", "Dashboard UI listen address")
	cmd.Flags().DurationVar(&vaultIdle, "vault-idle-timeout", 5*time.Minute, "Idle duration before Vault sleeps")
	cmd.Flags().BoolVar(&vaultOnly, "vault-only", false, "Alias for --no-orbit")
	cmd.Flags().BoolVar(&noOrbit, "no-orbit", false, "Do not start Orbit")
	cmd.Flags().BoolVar(&noVault, "no-vault", false, "Do not start Vault")
	cmd.Flags().BoolVarP(&noFrontend, "no-frontend", "f", false, "Do not start the Dashboard UI")
	return cmd
}

func findDashboardDist() string {
	for _, p := range []string{"dashboard/dist", "../dashboard/dist"} {
		if info, err := os.Stat(filepath.Join(p, "index.html")); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func newUIHandler(distDir, orbitAddr, vaultAddr string, hasOrbit, hasVault bool) http.Handler {
	mux := http.NewServeMux()
	if hasOrbit {
		if u, err := url.Parse("http://" + orbitAddr); err == nil {
			mux.Handle("/v1/", httputil.NewSingleHostReverseProxy(u))
		}
	}
	if hasVault {
		if u, err := url.Parse("http://" + vaultAddr); err == nil {
			proxy := httputil.NewSingleHostReverseProxy(u)
			mux.Handle("/vault/", http.StripPrefix("/vault", proxy))
		}
	}
	fs := http.FileServer(http.Dir(distDir))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		target := filepath.Join(distDir, filepath.Clean(r.URL.Path))
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(distDir, "index.html"))
	})
	return mux
}

func newStatusCmd(controlAddr *string) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show Nebula service status",
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := http.Get("http://" + *controlAddr + "/status")
			if err != nil {
				fmt.Fprintln(cmd.OutOrStdout(), "supervisor: stopped")
				return nil
			}
			defer resp.Body.Close()
			var st statusResponse
			if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "supervisor: %s\norbit:      %s\nvault:      %s\ndata_dir:   %s\n",
				st.Supervisor, st.Orbit, st.Vault, st.DataDir)
			return nil
		},
	}
}

func newDownCmd(controlAddr *string) *cobra.Command {
	return &cobra.Command{
		Use:   "down",
		Short: "Stop the running Nebula supervisor",
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := http.Post("http://"+*controlAddr+"/shutdown", "application/json", nil)
			if err != nil {
				fmt.Fprintln(cmd.OutOrStdout(), "nebula is not running")
				return nil
			}
			_ = resp.Body.Close()
			fmt.Fprintln(cmd.OutOrStdout(), "nebula shutdown requested")
			return nil
		},
	}
}

func newCleanCmd(controlAddr, dataDir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "clean",
		Short: "Stop Nebula and remove all managed containers, volumes, networks, and local state",
		RunE: func(cmd *cobra.Command, args []string) error {
			if resp, err := http.Post("http://"+*controlAddr+"/shutdown", "application/json", nil); err == nil {
				_ = resp.Body.Close()
				time.Sleep(300 * time.Millisecond)
			}
			dir := *dataDir
			if dir == "" {
				var err error
				dir, err = defaultDataDir()
				if err != nil {
					return err
				}
			}
			rep, err := cleanup.Clean(context.Background(), cleanup.ExecRunner{}, dir)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "cleaned: containers=%d volumes=%d network_removed=%v data_dir_removed=%v\n",
				rep.ContainersRemoved, rep.VolumesRemoved, rep.NetworkRemoved, rep.DataDirRemoved)
			return nil
		},
	}
}

func main() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
