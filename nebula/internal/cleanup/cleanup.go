package cleanup

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// Runner executes external commands (abstracted for testing).
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

type Report struct {
	ContainersRemoved int
	VolumesRemoved    int
	NetworkRemoved    bool
	DataDirRemoved    bool
}

// Clean removes all Nebula/Orbit Docker containers, orbit-* volumes, the
// orbit-net network, and the local dataDir (~/.nebula) so zero residue remains.
func Clean(ctx context.Context, r Runner, dataDir string) (Report, error) {
	var rep Report

	// 1. Remove managed containers
	if out, err := r.Run(ctx, "docker", "ps", "-aq", "--filter", "label=orbit.managed=true"); err == nil {
		ids := splitLines(out)
		if len(ids) > 0 {
			args := append([]string{"rm", "-f"}, ids...)
			if _, err := r.Run(ctx, "docker", args...); err == nil {
				rep.ContainersRemoved = len(ids)
			}
		}
	}

	// 2. Remove orbit-* volumes
	if out, err := r.Run(ctx, "docker", "volume", "ls", "-q", "--filter", "name=orbit-"); err == nil {
		vols := splitLines(out)
		if len(vols) > 0 {
			args := append([]string{"volume", "rm", "-f"}, vols...)
			if _, err := r.Run(ctx, "docker", args...); err == nil {
				rep.VolumesRemoved = len(vols)
			}
		}
	}

	// 3. Remove orbit-net bridge network
	if _, err := r.Run(ctx, "docker", "network", "rm", "orbit-net"); err == nil {
		rep.NetworkRemoved = true
	}

	// 4. Remove local ~/.nebula directory
	if dataDir != "" {
		if _, err := os.Stat(dataDir); err == nil {
			if err := os.RemoveAll(dataDir); err != nil {
				return rep, err
			}
			rep.DataDirRemoved = true
		}
	}

	return rep, nil
}

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}
