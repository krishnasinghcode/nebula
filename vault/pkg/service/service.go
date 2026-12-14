package service

import (
	"io"
	"net/http"
	"os"
	"path/filepath"

	"vault/internal/api"
	"vault/internal/blob"
	"vault/internal/store"
)

// Config configures an embeddable Vault HTTP handler.
type Config struct {
	DataDir       string
	Token         string
	MaxObjectSize int64
	MaxTotalBytes int64
}

// Start initializes Vault's SQLite store and blob engine and returns an
// authenticated http.Handler along with a Closer for clean shutdown.
func Start(cfg Config) (http.Handler, io.Closer, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, nil, err
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "vault.db"))
	if err != nil {
		return nil, nil, err
	}
	bs, err := blob.New(cfg.DataDir, cfg.MaxObjectSize)
	if err != nil {
		_ = st.Close()
		return nil, nil, err
	}
	h := api.New(api.Config{
		Store:         st,
		Blobs:         bs,
		Token:         cfg.Token,
		MaxTotalBytes: cfg.MaxTotalBytes,
	})
	return h, st, nil
}
