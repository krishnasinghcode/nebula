# Vault — Object Storage Feature Specification

> **Status: Implemented (v1 MVP)** — all v1 bucket, object, CLI, quota, and security requirements are implemented and tested.

## 1. Overview

**Nebula Vault** is Nebula's S3-inspired object storage service. Its goal is to let developers create buckets and store, retrieve, list, and delete objects (images, text, logs, archives, binaries, etc.) through a cloud-familiar HTTP API and CLI, running locally or on modest self-hosted hardware without cloud provider costs.

## 2. Core Concepts

- **Bucket:** A uniquely named top-level namespace for objects (e.g., `app-backups`). Objects in one bucket are strictly isolated from other buckets.
- **Object:** A binary payload stored in a bucket, identified by a flat string **key** (e.g., `2026/12/db.tar.gz`), along with metadata (`Content-Type`, `Size`, `ETag` SHA-256, `CreatedAt`, `UpdatedAt`).
- **Blob:** The immutable, content-addressed file bytes stored on disk, decoupled from the user-facing bucket/key namespace.

## 3. Scope (v1 MVP)

### Included in v1
- **Bucket operations:**
  - Create bucket (`PUT /{bucket}`) — validates bucket naming rules; returns `409 Conflict` if it already exists.
  - List buckets (`GET /`) — returns all buckets with creation timestamps.
  - Head/check bucket (`HEAD /{bucket}`) — `200 OK` or `404 Not Found`.
  - Delete empty bucket (`DELETE /{bucket}`) — rejects with `409 Conflict` if the bucket still contains objects.
- **Object operations:**
  - Put object (`PUT /{bucket}/{key}`) — streaming upload, computes SHA-256 ETag, writes atomically, stores metadata in SQLite.
  - Get object (`GET /{bucket}/{key}`) — streaming download with `Content-Type`, `Content-Length`, `ETag`, and `Last-Modified` headers (supports `Range` requests if straightforward).
  - Head object (`HEAD /{bucket}/{key}`) — returns metadata headers without body.
  - Delete object (`DELETE /{bucket}/{key}`) — removes metadata and garbage-collects unreferenced blobs.
  - List objects (`GET /{bucket}?list-type=2&prefix=...&delimiter=...&max-keys=...&continuation-token=...`) — `ListObjectsV2`-style listing with prefix/delimiter filtering and cursor pagination.
- **CLI (`vault`):**
  - `vault serve` — starts the local HTTP server (`127.0.0.1` by default, bearer token auth).
  - `vault bucket create|list|delete`
  - `vault object put|get|list|head|delete`
  - `vault version`

### Non-Goals (v1)
- Multi-region replication, object versioning, lifecycle policies, or archival tiers.
- Multipart uploads (deferred to v1.1).
- Presigned URLs (deferred to v1.1).
- Complex IAM bucket policies / ACLs (v1 uses bearer token auth matching Orbit's local-first model).
- Static website hosting.

## 4. Security & Validation

- **Localhost binding by default:** Bind to `127.0.0.1` unless explicitly configured.
- **Authentication:** Require bearer token auth on all endpoints (token auto-generated at `~/.vault/token` with `0600` permissions on first run, matching Orbit). Never log tokens.
- **Bucket & key validation:**
  - Bucket names: lowercase alphanumeric and hyphens (`3–63` chars, no leading/trailing hyphen, no `..` or `/`).
  - Object keys: non-empty UTF-8 (`≤1024` bytes), reject `..` path segments and null bytes.
  - Never map user-supplied bucket names or keys directly to OS filesystem paths.
- **Storage quotas:** Configurable max object size and total storage quota to prevent disk exhaustion.
