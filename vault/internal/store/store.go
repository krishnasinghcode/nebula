package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrBucketExists   = errors.New("bucket already exists")
	ErrBucketNotFound = errors.New("bucket not found")
	ErrBucketNotEmpty = errors.New("bucket is not empty")
	ErrObjectNotFound = errors.New("object not found")
)

type Bucket struct {
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

type ObjectMeta struct {
	Bucket      string `json:"bucket"`
	Key         string `json:"key"`
	Size        int64  `json:"size"`
	ETag        string `json:"etag"`
	ContentType string `json:"content_type"`
	BlobID      string `json:"-"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type ListOptions struct {
	Bucket            string
	Prefix            string
	Delimiter         string
	MaxKeys           int
	ContinuationToken string
}

type ListResult struct {
	Bucket                string       `json:"bucket"`
	Prefix                string       `json:"prefix,omitempty"`
	Delimiter             string       `json:"delimiter,omitempty"`
	MaxKeys               int          `json:"max_keys"`
	IsTruncated           bool         `json:"is_truncated"`
	NextContinuationToken string       `json:"next_continuation_token,omitempty"`
	Objects               []ObjectMeta `json:"objects"`
	CommonPrefixes        []string     `json:"common_prefixes,omitempty"`
}

type Store struct {
	db *sql.DB
}

func Open(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS buckets (
	name TEXT PRIMARY KEY,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS objects (
	bucket TEXT NOT NULL,
	key TEXT NOT NULL,
	size INTEGER NOT NULL,
	etag TEXT NOT NULL,
	content_type TEXT NOT NULL,
	blob_id TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (bucket, key),
	FOREIGN KEY (bucket) REFERENCES buckets(name)
);

CREATE INDEX IF NOT EXISTS idx_objects_blob_id ON objects(blob_id);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	return nil
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func (s *Store) CreateBucket(ctx context.Context, name string) (Bucket, error) {
	if err := ValidateBucketName(name); err != nil {
		return Bucket{}, err
	}
	b := Bucket{Name: name, CreatedAt: nowRFC3339()}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO buckets (name, created_at) VALUES (?, ?) ON CONFLICT(name) DO NOTHING`,
		b.Name, b.CreatedAt,
	)
	if err != nil {
		return Bucket{}, fmt.Errorf("create bucket: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Bucket{}, ErrBucketExists
	}
	return b, nil
}

func (s *Store) ListBuckets(ctx context.Context) ([]Bucket, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, created_at FROM buckets ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list buckets: %w", err)
	}
	defer rows.Close()

	out := make([]Bucket, 0)
	for rows.Next() {
		var b Bucket
		if err := rows.Scan(&b.Name, &b.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan bucket: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) HeadBucket(ctx context.Context, name string) (Bucket, error) {
	if err := ValidateBucketName(name); err != nil {
		return Bucket{}, err
	}
	var b Bucket
	err := s.db.QueryRowContext(ctx, `SELECT name, created_at FROM buckets WHERE name = ?`, name).
		Scan(&b.Name, &b.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Bucket{}, ErrBucketNotFound
	}
	if err != nil {
		return Bucket{}, fmt.Errorf("head bucket: %w", err)
	}
	return b, nil
}

func (s *Store) DeleteBucket(ctx context.Context, name string) error {
	if err := ValidateBucketName(name); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM buckets WHERE name = ?`, name).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrBucketNotFound
	}
	if err != nil {
		return fmt.Errorf("check bucket: %w", err)
	}

	var objCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM objects WHERE bucket = ?`, name).Scan(&objCount); err != nil {
		return fmt.Errorf("count objects: %w", err)
	}
	if objCount > 0 {
		return ErrBucketNotEmpty
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM buckets WHERE name = ?`, name); err != nil {
		return fmt.Errorf("delete bucket: %w", err)
	}
	return tx.Commit()
}

// PutObjectMeta inserts or updates object metadata and returns the previous
// blob_id if the object was overwritten.
func (s *Store) PutObjectMeta(ctx context.Context, meta ObjectMeta) (string, error) {
	if err := ValidateBucketName(meta.Bucket); err != nil {
		return "", err
	}
	if err := ValidateObjectKey(meta.Key); err != nil {
		return "", err
	}
	if meta.ContentType == "" {
		meta.ContentType = "application/octet-stream"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM buckets WHERE name = ?`, meta.Bucket).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBucketNotFound
	}
	if err != nil {
		return "", fmt.Errorf("check bucket: %w", err)
	}

	var oldBlobID string
	err = tx.QueryRowContext(ctx,
		`SELECT blob_id FROM objects WHERE bucket = ? AND key = ?`,
		meta.Bucket, meta.Key,
	).Scan(&oldBlobID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("check existing object: %w", err)
	}

	now := nowRFC3339()
	if meta.CreatedAt == "" {
		meta.CreatedAt = now
	}
	meta.UpdatedAt = now

	_, err = tx.ExecContext(ctx, `
INSERT INTO objects (bucket, key, size, etag, content_type, blob_id, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(bucket, key) DO UPDATE SET
	size = excluded.size,
	etag = excluded.etag,
	content_type = excluded.content_type,
	blob_id = excluded.blob_id,
	updated_at = excluded.updated_at
`, meta.Bucket, meta.Key, meta.Size, meta.ETag, meta.ContentType, meta.BlobID, meta.CreatedAt, meta.UpdatedAt)
	if err != nil {
		return "", fmt.Errorf("upsert object: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit object: %w", err)
	}
	return oldBlobID, nil
}

func (s *Store) GetObjectMeta(ctx context.Context, bucket, key string) (ObjectMeta, error) {
	if err := ValidateBucketName(bucket); err != nil {
		return ObjectMeta{}, err
	}
	if err := ValidateObjectKey(key); err != nil {
		return ObjectMeta{}, err
	}
	var m ObjectMeta
	err := s.db.QueryRowContext(ctx, `
SELECT bucket, key, size, etag, content_type, blob_id, created_at, updated_at
FROM objects WHERE bucket = ? AND key = ?`, bucket, key).
		Scan(&m.Bucket, &m.Key, &m.Size, &m.ETag, &m.ContentType, &m.BlobID, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ObjectMeta{}, ErrObjectNotFound
	}
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("get object meta: %w", err)
	}
	return m, nil
}

func (s *Store) DeleteObjectMeta(ctx context.Context, bucket, key string) (string, error) {
	if err := ValidateBucketName(bucket); err != nil {
		return "", err
	}
	if err := ValidateObjectKey(key); err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var blobID string
	err = tx.QueryRowContext(ctx,
		`SELECT blob_id FROM objects WHERE bucket = ? AND key = ?`,
		bucket, key,
	).Scan(&blobID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrObjectNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lookup object: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM objects WHERE bucket = ? AND key = ?`, bucket, key); err != nil {
		return "", fmt.Errorf("delete object: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit delete: %w", err)
	}
	return blobID, nil
}

func (s *Store) CountBlobRefs(ctx context.Context, blobID string) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM objects WHERE blob_id = ?`, blobID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count blob refs: %w", err)
	}
	return count, nil
}

func (s *Store) TotalBytes(ctx context.Context) (int64, error) {
	var total sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM objects`).Scan(&total); err != nil {
		return 0, fmt.Errorf("sum object sizes: %w", err)
	}
	return total.Int64, nil
}

func (s *Store) ListObjectsV2(ctx context.Context, opts ListOptions) (ListResult, error) {
	if _, err := s.HeadBucket(ctx, opts.Bucket); err != nil {
		return ListResult{}, err
	}
	maxKeys := opts.MaxKeys
	if maxKeys <= 0 || maxKeys > 1000 {
		maxKeys = 1000
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT bucket, key, size, etag, content_type, blob_id, created_at, updated_at
FROM objects
WHERE bucket = ? AND key >= ? AND key > ?
ORDER BY key ASC`,
		opts.Bucket, opts.Prefix, opts.ContinuationToken,
	)
	if err != nil {
		return ListResult{}, fmt.Errorf("list objects: %w", err)
	}
	defer rows.Close()

	res := ListResult{
		Bucket:    opts.Bucket,
		Prefix:    opts.Prefix,
		Delimiter: opts.Delimiter,
		MaxKeys:   maxKeys,
		Objects:   make([]ObjectMeta, 0),
	}

	seenPrefixes := make(map[string]struct{})
	count := 0
	var lastReturnedKey string

	for rows.Next() {
		var m ObjectMeta
		if err := rows.Scan(&m.Bucket, &m.Key, &m.Size, &m.ETag, &m.ContentType, &m.BlobID, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return ListResult{}, fmt.Errorf("scan object: %w", err)
		}
		if !strings.HasPrefix(m.Key, opts.Prefix) {
			break
		}

		if opts.Delimiter != "" {
			rest := strings.TrimPrefix(m.Key, opts.Prefix)
			if idx := strings.Index(rest, opts.Delimiter); idx >= 0 {
				cp := opts.Prefix + rest[:idx+len(opts.Delimiter)]
				if _, ok := seenPrefixes[cp]; ok {
					continue
				}
				if count >= maxKeys {
					res.IsTruncated = true
					res.NextContinuationToken = lastReturnedKey
					break
				}
				seenPrefixes[cp] = struct{}{}
				res.CommonPrefixes = append(res.CommonPrefixes, cp)
				count++
				lastReturnedKey = m.Key
				continue
			}
		}

		if count >= maxKeys {
			res.IsTruncated = true
			res.NextContinuationToken = lastReturnedKey
			break
		}
		res.Objects = append(res.Objects, m)
		count++
		lastReturnedKey = m.Key
	}

	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}
	return res, nil
}
