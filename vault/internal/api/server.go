package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"vault/internal/auth"
	"vault/internal/blob"
	"vault/internal/store"
)

type Server struct {
	store         *store.Store
	blobs         *blob.BlobStore
	maxTotalBytes int64
	router        http.Handler
}

type Config struct {
	Store         *store.Store
	Blobs         *blob.BlobStore
	Token         string
	MaxTotalBytes int64
}

func New(cfg Config) *Server {
	s := &Server{
		store:         cfg.Store,
		blobs:         cfg.Blobs,
		maxTotalBytes: cfg.MaxTotalBytes,
	}

	r := chi.NewRouter()
	r.Use(rejectPathTraversal)
	r.Use(auth.Middleware(cfg.Token))

	r.Get("/healthz", s.handleHealth)
	r.Get("/", s.handleListBuckets)

	r.Put("/{bucket}", s.handleCreateBucket)
	r.Head("/{bucket}", s.handleHeadBucket)
	r.Delete("/{bucket}", s.handleDeleteBucket)
	r.Get("/{bucket}", s.handleListObjects)

	r.Put("/{bucket}/*", s.handlePutObject)
	r.Get("/{bucket}/*", s.handleGetObject)
	r.Head("/{bucket}/*", s.handleHeadObject)
	r.Delete("/{bucket}/*", s.handleDeleteObject)

	s.router = r
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

func rejectPathTraversal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.ToLower(r.RequestURI)
		if strings.Contains(raw, "..") || strings.Contains(raw, "%2e%2e") {
			writeError(w, http.StatusBadRequest, "invalid path")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func mapStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInvalidBucketName), errors.Is(err, store.ErrInvalidObjectKey):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrBucketExists), errors.Is(err, store.ErrBucketNotEmpty):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrBucketNotFound), errors.Is(err, store.ErrObjectNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleListBuckets(w http.ResponseWriter, r *http.Request) {
	buckets, err := s.store.ListBuckets(r.Context())
	if err != nil {
		mapStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"buckets": buckets})
}

func (s *Server) handleCreateBucket(w http.ResponseWriter, r *http.Request) {
	bucket := chi.URLParam(r, "bucket")
	b, err := s.store.CreateBucket(r.Context(), bucket)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (s *Server) handleHeadBucket(w http.ResponseWriter, r *http.Request) {
	bucket := chi.URLParam(r, "bucket")
	if _, err := s.store.HeadBucket(r.Context(), bucket); err != nil {
		mapStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleDeleteBucket(w http.ResponseWriter, r *http.Request) {
	bucket := chi.URLParam(r, "bucket")
	if err := s.store.DeleteBucket(r.Context(), bucket); err != nil {
		mapStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListObjects(w http.ResponseWriter, r *http.Request) {
	bucket := chi.URLParam(r, "bucket")
	q := r.URL.Query()
	maxKeys := 1000
	if mk := q.Get("max-keys"); mk != "" {
		parsed, err := strconv.Atoi(mk)
		if err != nil || parsed < 1 {
			writeError(w, http.StatusBadRequest, "invalid max-keys")
			return
		}
		maxKeys = parsed
	}

	res, err := s.store.ListObjectsV2(r.Context(), store.ListOptions{
		Bucket:            bucket,
		Prefix:            q.Get("prefix"),
		Delimiter:         q.Get("delimiter"),
		MaxKeys:           maxKeys,
		ContinuationToken: q.Get("continuation-token"),
	})
	if err != nil {
		mapStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePutObject(w http.ResponseWriter, r *http.Request) {
	bucket := chi.URLParam(r, "bucket")
	key := chi.URLParam(r, "*")

	if _, err := s.store.HeadBucket(r.Context(), bucket); err != nil {
		mapStoreError(w, err)
		return
	}
	if err := store.ValidateObjectKey(key); err != nil {
		mapStoreError(w, err)
		return
	}

	if s.maxTotalBytes > 0 {
		used, err := s.store.TotalBytes(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to check storage quota")
			return
		}
		if used >= s.maxTotalBytes {
			writeError(w, http.StatusInsufficientStorage, "storage quota exceeded")
			return
		}
	}

	putRes, err := s.blobs.Put(r.Body)
	if err != nil {
		if errors.Is(err, blob.ErrObjectTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to store object")
		return
	}

	if s.maxTotalBytes > 0 {
		used, err := s.store.TotalBytes(r.Context())
		if err == nil && used+putRes.Size > s.maxTotalBytes {
			s.gcBlobIfUnused(r.Context(), putRes.BlobID)
			writeError(w, http.StatusInsufficientStorage, "storage quota exceeded")
			return
		}
	}

	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}

	meta := store.ObjectMeta{
		Bucket:      bucket,
		Key:         key,
		Size:        putRes.Size,
		ETag:        putRes.ETag,
		ContentType: ct,
		BlobID:      putRes.BlobID,
	}
	oldBlobID, err := s.store.PutObjectMeta(r.Context(), meta)
	if err != nil {
		s.gcBlobIfUnused(r.Context(), putRes.BlobID)
		mapStoreError(w, err)
		return
	}
	if oldBlobID != "" && oldBlobID != putRes.BlobID {
		s.gcBlobIfUnused(r.Context(), oldBlobID)
	}

	saved, err := s.store.GetObjectMeta(r.Context(), bucket, key)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	w.Header().Set("ETag", `"`+saved.ETag+`"`)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleGetObject(w http.ResponseWriter, r *http.Request) {
	bucket := chi.URLParam(r, "bucket")
	key := chi.URLParam(r, "*")

	meta, err := s.store.GetObjectMeta(r.Context(), bucket, key)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	f, err := s.blobs.Open(meta.BlobID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "object data unavailable")
		return
	}
	defer f.Close()

	modTime, err := time.Parse(time.RFC3339Nano, meta.UpdatedAt)
	if err != nil {
		modTime = time.Now().UTC()
	}
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("ETag", `"`+meta.ETag+`"`)
	http.ServeContent(w, r, meta.Key, modTime, f)
}

func (s *Server) handleHeadObject(w http.ResponseWriter, r *http.Request) {
	bucket := chi.URLParam(r, "bucket")
	key := chi.URLParam(r, "*")

	meta, err := s.store.GetObjectMeta(r.Context(), bucket, key)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	w.Header().Set("ETag", `"`+meta.ETag+`"`)
	if modTime, err := time.Parse(time.RFC3339Nano, meta.UpdatedAt); err == nil {
		w.Header().Set("Last-Modified", modTime.UTC().Format(http.TimeFormat))
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleDeleteObject(w http.ResponseWriter, r *http.Request) {
	bucket := chi.URLParam(r, "bucket")
	key := chi.URLParam(r, "*")

	blobID, err := s.store.DeleteObjectMeta(r.Context(), bucket, key)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	s.gcBlobIfUnused(r.Context(), blobID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) gcBlobIfUnused(ctx context.Context, blobID string) {
	if blobID == "" {
		return
	}
	refs, err := s.store.CountBlobRefs(ctx, blobID)
	if err == nil && refs == 0 {
		_ = s.blobs.Delete(blobID)
	}
}
