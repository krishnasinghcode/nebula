package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nebula/internal/lazy"
	vaultservice "vault/pkg/service"
)

func TestVersionAndToken(t *testing.T) {
	cmd := newRootCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("version: %v", err)
	}
	if !strings.Contains(buf.String(), "nebula ") {
		t.Fatalf("unexpected output: %q", buf.String())
	}

	dir := t.TempDir()
	tok, err := loadOrCreateToken(dir)
	if err != nil || len(tok) != 64 {
		t.Fatalf("token mismatch: len=%d err=%v", len(tok), err)
	}
}

func TestLazyVaultIntegration(t *testing.T) {
	dir := t.TempDir()
	const tok = "nebula-shared-token"

	lv := lazy.New(100*time.Millisecond, func() (http.Handler, io.Closer, error) {
		return vaultservice.Start(vaultservice.Config{
			DataDir: filepath.Join(dir, "vault"),
			Token:   tok,
		})
	})
	defer lv.Close()

	if lv.State() != "sleeping" {
		t.Fatalf("expected sleeping initially")
	}

	// First authenticated request wakes Vault and creates bucket
	req := httptest.NewRequest(http.MethodPut, "/photos", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	lv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	if lv.State() != "active" {
		t.Fatalf("expected active after request")
	}
}
