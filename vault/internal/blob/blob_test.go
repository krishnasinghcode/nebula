package blob

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBlobPutOpenDelete(t *testing.T) {
	root := t.TempDir()
	bs, err := New(root, 1024)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	payload := []byte("hello nebula vault")
	expectedHash := sha256.Sum256(payload)
	expectedHex := hex.EncodeToString(expectedHash[:])

	res, err := bs.Put(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if res.Size != int64(len(payload)) || res.BlobID != expectedHex || res.ETag != expectedHex {
		t.Fatalf("unexpected PutResult: %+v", res)
	}

	f, err := bs.Open(res.BlobID)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("read mismatch: got=%q err=%v", got, err)
	}

	if err := bs.Delete(res.BlobID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := bs.Open(res.BlobID); !errors.Is(err, ErrBlobNotFound) {
		t.Fatalf("expected ErrBlobNotFound after delete, got %v", err)
	}
}

func TestBlobMaxObjectSizeCleanup(t *testing.T) {
	root := t.TempDir()
	bs, err := New(root, 10)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, err = bs.Put(strings.NewReader("0123456789abcdef"))
	if !errors.Is(err, ErrObjectTooLarge) {
		t.Fatalf("expected ErrObjectTooLarge, got %v", err)
	}

	// Ensure tmp directory has no leftover files
	entries, err := os.ReadDir(filepath.Join(root, "tmp"))
	if err != nil {
		t.Fatalf("ReadDir tmp: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty tmp dir, found %d entries", len(entries))
	}
}

func TestBlobInvalidIDRejected(t *testing.T) {
	bs, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := bs.Open("../etc/passwd"); !errors.Is(err, ErrInvalidBlobID) {
		t.Fatalf("expected ErrInvalidBlobID, got %v", err)
	}
}
