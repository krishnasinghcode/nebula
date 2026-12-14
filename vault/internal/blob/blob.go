package blob

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var (
	ErrObjectTooLarge = errors.New("object exceeds maximum allowed size")
	ErrInvalidBlobID  = errors.New("invalid blob id")
	ErrBlobNotFound   = errors.New("blob not found")
)

type PutResult struct {
	BlobID string
	Size   int64
	ETag   string
}

type BlobStore struct {
	rootDir       string
	maxObjectSize int64
}

func New(rootDir string, maxObjectSize int64) (*BlobStore, error) {
	for _, sub := range []string{"blobs", "tmp"} {
		if err := os.MkdirAll(filepath.Join(rootDir, sub), 0o750); err != nil {
			return nil, fmt.Errorf("create %s dir: %w", sub, err)
		}
	}
	return &BlobStore{
		rootDir:       rootDir,
		maxObjectSize: maxObjectSize,
	}, nil
}

func (b *BlobStore) blobPath(blobID string) (string, error) {
	if len(blobID) != 64 {
		return "", ErrInvalidBlobID
	}
	for i := 0; i < len(blobID); i++ {
		c := blobID[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", ErrInvalidBlobID
		}
	}
	return filepath.Join(b.rootDir, "blobs", blobID[:2], blobID), nil
}

// Put streams r to a temp file, computes its SHA-256 hash and size, enforces
// maxObjectSize, and atomically moves it to content-addressed storage.
func (b *BlobStore) Put(r io.Reader) (PutResult, error) {
	tmpDir := filepath.Join(b.rootDir, "tmp")
	f, err := os.CreateTemp(tmpDir, "upload-*")
	if err != nil {
		return PutResult{}, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		_ = f.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	src := r
	if b.maxObjectSize > 0 {
		src = io.LimitReader(r, b.maxObjectSize+1)
	}

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), src)
	if err != nil {
		return PutResult{}, fmt.Errorf("stream blob: %w", err)
	}
	if b.maxObjectSize > 0 && n > b.maxObjectSize {
		return PutResult{}, ErrObjectTooLarge
	}
	if err := f.Close(); err != nil {
		return PutResult{}, fmt.Errorf("close temp file: %w", err)
	}

	sum := hex.EncodeToString(h.Sum(nil))
	dstPath, err := b.blobPath(sum)
	if err != nil {
		return PutResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o750); err != nil {
		return PutResult{}, fmt.Errorf("create shard dir: %w", err)
	}

	if _, err := os.Stat(dstPath); err == nil {
		// Content-addressed blob already exists; temp file can be removed.
		return PutResult{BlobID: sum, Size: n, ETag: sum}, nil
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return PutResult{}, fmt.Errorf("commit blob: %w", err)
	}
	cleanup = false
	return PutResult{BlobID: sum, Size: n, ETag: sum}, nil
}

func (b *BlobStore) Open(blobID string) (*os.File, error) {
	p, err := b.blobPath(blobID)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrBlobNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("open blob: %w", err)
	}
	return f, nil
}

func (b *BlobStore) Delete(blobID string) error {
	p, err := b.blobPath(blobID)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
