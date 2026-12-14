package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "vault.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestValidation(t *testing.T) {
	validBuckets := []string{"abc", "my-bucket-1", "a1b2c3"}
	for _, b := range validBuckets {
		if err := ValidateBucketName(b); err != nil {
			t.Errorf("expected valid bucket %q, got %v", b, err)
		}
	}

	invalidBuckets := []string{"ab", "MyBucket", "-abc", "abc-", "a..b", "a/b", "a_b"}
	for _, b := range invalidBuckets {
		if err := ValidateBucketName(b); !errors.Is(err, ErrInvalidBucketName) {
			t.Errorf("expected ErrInvalidBucketName for %q, got %v", b, err)
		}
	}

	validKeys := []string{"file.txt", "2026/12/db.tar.gz", "a/b/c"}
	for _, k := range validKeys {
		if err := ValidateObjectKey(k); err != nil {
			t.Errorf("expected valid key %q, got %v", k, err)
		}
	}

	invalidKeys := []string{"", "/abs", "../escape", "a/../b", "a\\b", "a\x00b"}
	for _, k := range invalidKeys {
		if err := ValidateObjectKey(k); !errors.Is(err, ErrInvalidObjectKey) {
			t.Errorf("expected ErrInvalidObjectKey for %q, got %v", k, err)
		}
	}
}

func TestBucketsAndObjectsLifecycle(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if _, err := s.CreateBucket(ctx, "assets"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	if _, err := s.CreateBucket(ctx, "assets"); !errors.Is(err, ErrBucketExists) {
		t.Fatalf("expected ErrBucketExists, got %v", err)
	}

	// Put objects in two buckets with same key -> strictly isolated
	if _, err := s.CreateBucket(ctx, "backups"); err != nil {
		t.Fatalf("CreateBucket backups: %v", err)
	}
	if _, err := s.PutObjectMeta(ctx, ObjectMeta{
		Bucket: "assets", Key: "data.json", Size: 10, ETag: "e1", BlobID: "b1",
	}); err != nil {
		t.Fatalf("PutObjectMeta assets: %v", err)
	}
	if _, err := s.PutObjectMeta(ctx, ObjectMeta{
		Bucket: "backups", Key: "data.json", Size: 20, ETag: "e2", BlobID: "b2",
	}); err != nil {
		t.Fatalf("PutObjectMeta backups: %v", err)
	}

	m1, err := s.GetObjectMeta(ctx, "assets", "data.json")
	if err != nil || m1.Size != 10 {
		t.Fatalf("unexpected assets meta: %+v, err=%v", m1, err)
	}
	m2, err := s.GetObjectMeta(ctx, "backups", "data.json")
	if err != nil || m2.Size != 20 {
		t.Fatalf("unexpected backups meta: %+v, err=%v", m2, err)
	}

	// Overwrite returns old blob ID
	oldBlob, err := s.PutObjectMeta(ctx, ObjectMeta{
		Bucket: "assets", Key: "data.json", Size: 15, ETag: "e3", BlobID: "b3",
	})
	if err != nil || oldBlob != "b1" {
		t.Fatalf("expected oldBlob=b1, got %q, err=%v", oldBlob, err)
	}

	// Non-empty bucket cannot be deleted
	if err := s.DeleteBucket(ctx, "assets"); !errors.Is(err, ErrBucketNotEmpty) {
		t.Fatalf("expected ErrBucketNotEmpty, got %v", err)
	}

	// TotalBytes reflects 15 + 20 = 35
	total, err := s.TotalBytes(ctx)
	if err != nil || total != 35 {
		t.Fatalf("expected TotalBytes=35, got %d (err=%v)", total, err)
	}

	// Delete object and then bucket
	delBlob, err := s.DeleteObjectMeta(ctx, "assets", "data.json")
	if err != nil || delBlob != "b3" {
		t.Fatalf("expected delBlob=b3, got %q (err=%v)", delBlob, err)
	}
	if err := s.DeleteBucket(ctx, "assets"); err != nil {
		t.Fatalf("DeleteBucket: %v", err)
	}
}

func TestListObjectsV2PrefixDelimiterPagination(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	if _, err := s.CreateBucket(ctx, "logs"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	keys := []string{"2026/01/a.log", "2026/01/b.log", "2026/02/c.log", "readme.txt"}
	for _, k := range keys {
		if _, err := s.PutObjectMeta(ctx, ObjectMeta{
			Bucket: "logs", Key: k, Size: 5, ETag: "et", BlobID: "id-" + k,
		}); err != nil {
			t.Fatalf("PutObjectMeta %s: %v", k, err)
		}
	}

	// Delimiter grouping at root
	res, err := s.ListObjectsV2(ctx, ListOptions{Bucket: "logs", Delimiter: "/"})
	if err != nil {
		t.Fatalf("ListObjectsV2: %v", err)
	}
	if len(res.CommonPrefixes) != 1 || res.CommonPrefixes[0] != "2026/" {
		t.Fatalf("unexpected common prefixes: %+v", res.CommonPrefixes)
	}
	if len(res.Objects) != 1 || res.Objects[0].Key != "readme.txt" {
		t.Fatalf("unexpected root objects: %+v", res.Objects)
	}

	// Pagination under 2026/01/
	p1, err := s.ListObjectsV2(ctx, ListOptions{Bucket: "logs", Prefix: "2026/01/", MaxKeys: 1})
	if err != nil || !p1.IsTruncated || len(p1.Objects) != 1 || p1.Objects[0].Key != "2026/01/a.log" {
		t.Fatalf("unexpected page 1: %+v, err=%v", p1, err)
	}
	p2, err := s.ListObjectsV2(ctx, ListOptions{
		Bucket: "logs", Prefix: "2026/01/", MaxKeys: 1, ContinuationToken: p1.NextContinuationToken,
	})
	if err != nil || p2.IsTruncated || len(p2.Objects) != 1 || p2.Objects[0].Key != "2026/01/b.log" {
		t.Fatalf("unexpected page 2: %+v, err=%v", p2, err)
	}
}
