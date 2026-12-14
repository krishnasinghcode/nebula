package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vault/internal/api"
	"vault/internal/auth"
	"vault/internal/blob"
	"vault/internal/store"
)

func TestVersionCommand(t *testing.T) {
	cmd := newRootCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("version failed: %v", err)
	}
	if !strings.Contains(buf.String(), "vault ") {
		t.Fatalf("unexpected version output: %q", buf.String())
	}
}

func TestAuthMiddleware(t *testing.T) {
	dir := t.TempDir()
	tok, err := auth.LoadOrCreateToken(dir)
	if err != nil {
		t.Fatalf("LoadOrCreateToken: %v", err)
	}
	if len(tok) != 64 {
		t.Fatalf("expected 64-char hex token, got %d", len(tok))
	}

	h := auth.Middleware(tok)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestCLIEndToEndFlow(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "vault.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	bs, err := blob.New(dir, 1024*1024)
	if err != nil {
		t.Fatalf("blob.New: %v", err)
	}

	const tok = "cli-test-token"
	ts := httptest.NewServer(api.New(api.Config{
		Store: st,
		Blobs: bs,
		Token: tok,
	}))
	defer ts.Close()

	runCLI := func(args ...string) string {
		t.Helper()
		cmd := newRootCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		full := append([]string{"--endpoint", ts.URL, "--token", tok}, args...)
		cmd.SetArgs(full)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("cli %v failed: %v\noutput: %s", args, err, out.String())
		}
		return out.String()
	}

	runCLI("bucket", "create", "photos")
	if out := runCLI("bucket", "list"); !strings.Contains(out, "photos") {
		t.Fatalf("expected photos in bucket list, got: %s", out)
	}

	srcFile := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(srcFile, []byte("nebula-vault-e2e"), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}

	runCLI("object", "put", "photos", "2026/sample.txt", srcFile)
	if out := runCLI("object", "list", "photos"); !strings.Contains(out, "2026/sample.txt") {
		t.Fatalf("expected object in list, got: %s", out)
	}

	dstFile := filepath.Join(dir, "downloaded.txt")
	runCLI("object", "get", "photos", "2026/sample.txt", dstFile)
	got, err := os.ReadFile(dstFile)
	if err != nil || string(got) != "nebula-vault-e2e" {
		t.Fatalf("downloaded content mismatch: %q (err=%v)", got, err)
	}

	runCLI("object", "delete", "photos", "2026/sample.txt")
	runCLI("bucket", "delete", "photos")
}
