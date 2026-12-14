# Nebula Vault — Architecture

> **Status: Implemented (v1 MVP)** — implemented in `vault/` and verified by unit, integration, and CLI E2E tests.

## 1. Purpose

Nebula Vault provides local, self-hosted S3-compatible object storage. It follows the same technology stack as Orbit (**Go + Chi + SQLite + Cobra**) to keep the platform consistent, lightweight, and easy to maintain.

## 2. High-Level Components

1. **HTTP API Server (`vault/internal/api/`)**
   - Built with `go-chi/chi`.
   - Exposes S3-compatible REST routes:
     - `GET /` — List buckets
     - `PUT /{bucket}`, `HEAD /{bucket}`, `DELETE /{bucket}`, `GET /{bucket}` — Bucket ops & `ListObjectsV2`
     - `PUT /{bucket}/{key...}`, `GET /{bucket}/{key...}`, `HEAD /{bucket}/{key...}`, `DELETE /{bucket}/{key...}` — Object ops
     - `GET /healthz` — Health check
   - Binds to `127.0.0.1:9000` (configurable) by default.
   - Enforces bearer-token authentication middleware and request size/quota limits.

2. **Metadata Store (`vault/internal/store/` — SQLite via `modernc.org/sqlite`)**
   - Single source of truth for buckets and objects.
   - Schema:
     - `buckets (name TEXT PRIMARY KEY, created_at TEXT NOT NULL)`
     - `objects (bucket TEXT NOT NULL, key TEXT NOT NULL, size INTEGER NOT NULL, etag TEXT NOT NULL, content_type TEXT NOT NULL, blob_id TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, PRIMARY KEY (bucket, key), FOREIGN KEY (bucket) REFERENCES buckets(name))`
   - Enforces `PRIMARY KEY (bucket, key)` at the database level so bucket data can never mix or collide.
   - Enables fast prefix/delimiter queries (`ListObjectsV2`) and pagination without scanning the filesystem.

3. **Blob Storage Engine (`vault/internal/blob/`)**
   - Stores raw object bytes on disk under `~/.vault/blobs/` (configurable).
   - Uses content-addressed or UUID-based filenames (e.g., `blobs/<2-char-prefix>/<sha256-or-uuid>`) — never raw user keys or bucket names — preventing path-traversal vulnerabilities and OS filename-length limits.
   - **Atomic writes:** Streams incoming upload bytes to a temporary file while computing SHA-256, checks size/quota limits, then atomically renames into place.
   - **Cleanup:** Deletes unreferenced blob files when objects are deleted or overwritten (reference-checked against SQLite).

4. **CLI Client (`vault/cmd/vault/`)**
   - Built with `cobra`, matching Orbit's CLI conventions (`--output json|table`, `--endpoint`, `--token`).

## 3. Integration with Orbit

- Vault runs as an independent service with no hard coupling to Orbit.
- Orbit Instances can reach Vault over the local host/bridge (when configured) to store backups, logs, or build artifacts.
