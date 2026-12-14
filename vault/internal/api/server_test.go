package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"vault/internal/blob"
	"vault/internal/store"
)

func newTestServer(t *testing.T, maxObjSize, maxTotalBytes int64) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "vault.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bs, err := blob.New(dir, maxObjSize)
	if err != nil {
		t.Fatalf("blob.New: %v", err)
	}

	const tok = "test-secret-token"
	srv := New(Config{
		Store:         st,
		Blobs:         bs,
		Token:         tok,
		MaxTotalBytes: maxTotalBytes,
	})
	return srv, tok
}

func doReq(t *testing.T, srv http.Handler, tok, method, path string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestBucketAndObjectLifecycle(t *testing.T) {
	srv, tok := newTestServer(t, 1024*1024, 10*1024*1024)

	// Unauthenticated -> 401
	if rec := doReq(t, srv, "", http.MethodGet, "/", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Create bucket
	if rec := doReq(t, srv, tok, http.MethodPut, "/media", nil); rec.Code != http.StatusCreated {
		t.Fatalf("create bucket: expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	// Duplicate bucket -> 409
	if rec := doReq(t, srv, tok, http.MethodPut, "/media", nil); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate bucket: expected 409, got %d", rec.Code)
	}

	// Put object
	payload := "hello vault object!"
	rec := doReq(t, srv, tok, http.MethodPut, "/media/docs/hello.txt", strings.NewReader(payload))
	if rec.Code != http.StatusOK {
		t.Fatalf("put object: expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") == "" {
		t.Fatalf("expected ETag header on PUT")
	}

	// Head object
	if rec := doReq(t, srv, tok, http.MethodHead, "/media/docs/hello.txt", nil); rec.Code != http.StatusOK {
		t.Fatalf("head object: expected 200, got %d", rec.Code)
	}

	// Get object
	rec = doReq(t, srv, tok, http.MethodGet, "/media/docs/hello.txt", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != payload {
		t.Fatalf("get object mismatch: code=%d body=%q", rec.Code, rec.Body.String())
	}

	// List objects
	rec = doReq(t, srv, tok, http.MethodGet, "/media?list-type=2&prefix=docs/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list objects: expected 200, got %d", rec.Code)
	}
	var listRes store.ListResult
	if err := json.NewDecoder(rec.Body).Decode(&listRes); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listRes.Objects) != 1 || listRes.Objects[0].Key != "docs/hello.txt" {
		t.Fatalf("unexpected list result: %+v", listRes)
	}

	// Cannot delete non-empty bucket
	if rec := doReq(t, srv, tok, http.MethodDelete, "/media", nil); rec.Code != http.StatusConflict {
		t.Fatalf("delete non-empty bucket: expected 409, got %d", rec.Code)
	}

	// Delete object then delete bucket
	if rec := doReq(t, srv, tok, http.MethodDelete, "/media/docs/hello.txt", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete object: expected 204, got %d", rec.Code)
	}
	if rec := doReq(t, srv, tok, http.MethodDelete, "/media", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete bucket: expected 204, got %d", rec.Code)
	}
}

func TestSecurityAndQuotas(t *testing.T) {
	// Max object size 10 bytes, max total 15 bytes
	srv, tok := newTestServer(t, 10, 15)

	if rec := doReq(t, srv, tok, http.MethodPut, "/sec", nil); rec.Code != http.StatusCreated {
		t.Fatalf("create bucket: %d", rec.Code)
	}

	// Path traversal rejected
	for _, p := range []string{"/sec/../etc/passwd", "/sec/%2e%2e/secret"} {
		if rec := doReq(t, srv, tok, http.MethodGet, p, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for traversal %q, got %d", p, rec.Code)
		}
	}

	// Oversized object rejected -> 413
	if rec := doReq(t, srv, tok, http.MethodPut, "/sec/big", bytes.NewReader(make([]byte, 12))); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", rec.Code)
	}

	// First 9-byte object succeeds
	if rec := doReq(t, srv, tok, http.MethodPut, "/sec/a", bytes.NewReader(make([]byte, 9))); rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Second 9-byte object exceeds 15-byte total quota -> 507
	if rec := doReq(t, srv, tok, http.MethodPut, "/sec/b", bytes.NewReader(make([]byte, 9))); rec.Code != http.StatusInsufficientStorage {
		t.Fatalf("expected 507, got %d", rec.Code)
	}
}
