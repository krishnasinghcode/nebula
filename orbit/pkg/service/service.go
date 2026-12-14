package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"orbit/internal/manager"
	"orbit/internal/runtime"
	"orbit/internal/server"
	"orbit/internal/store"
)

// Config configures an embeddable Orbit control-plane handler.
type Config struct {
	DataDir string
	Token   string
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

// Start initializes Orbit's SQLite store, Docker runtime, and reconciler, and
// returns the HTTP handler plus a Closer that stops the reconciler and closes DB.
func Start(ctx context.Context, cfg Config) (http.Handler, io.Closer, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("create orbit data dir: %w", err)
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "orbit.db"))
	if err != nil {
		return nil, nil, err
	}
	rt, err := runtime.NewDocker()
	if err != nil {
		_ = st.Close()
		return nil, nil, fmt.Errorf("connect to docker: %w", err)
	}
	mgr := manager.New(st, rt)
	rctx, cancel := context.WithCancel(ctx)
	mgr.StartReconciler(rctx, 5*time.Second)

	api := &server.API{Manager: mgr, Keys: st}
	handler := server.New(cfg.Token, rt, api)

	return handler, closerFunc(func() error {
		cancel()
		return st.Close()
	}), nil
}
