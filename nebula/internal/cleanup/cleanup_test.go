package cleanup

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type mockRunner struct {
	calls [][]string
}

func (m *mockRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	m.calls = append(m.calls, append([]string{name}, args...))
	if len(args) >= 2 && args[0] == "ps" {
		return "c1\nc2\n", nil
	}
	if len(args) >= 2 && args[0] == "volume" && args[1] == "ls" {
		return "orbit-1\n", nil
	}
	return "", nil
}

func TestCleanRemovesResourcesAndDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".nebula")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	mr := &mockRunner{}
	rep, err := Clean(context.Background(), mr, dir)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if rep.ContainersRemoved != 2 || rep.VolumesRemoved != 1 || !rep.NetworkRemoved || !rep.DataDirRemoved {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected data dir removed, stat err=%v", err)
	}

	want := [][]string{
		{"docker", "ps", "-aq", "--filter", "label=orbit.managed=true"},
		{"docker", "rm", "-f", "c1", "c2"},
		{"docker", "volume", "ls", "-q", "--filter", "name=orbit-"},
		{"docker", "volume", "rm", "-f", "orbit-1"},
		{"docker", "network", "rm", "orbit-net"},
	}
	if !reflect.DeepEqual(mr.calls, want) {
		t.Fatalf("calls mismatch:\ngot:  %v\nwant: %v", mr.calls, want)
	}
}
