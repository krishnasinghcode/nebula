# Vault — Design & Implementation Plan

> **Status: Completed (2026-12-14)** — all Phases 0–5 implemented and verified.

Related: [object-storage.md](../object-storage.md) · [vault.md](../../../architecture/vault.md)

---

## 0. Working Rules

- Follow the same Go stack as Orbit (`Go`, `chi`, `modernc.org/sqlite`, `cobra`).
- Each phase ends with passing `go vet ./...`, `go build ./...`, and `go test ./...`.
- Update this checklist as tasks are completed.
- Keep `vault/` self-contained under the repo root, alongside `orbit/`.

---

## 1. Progress Table

| Phase | Name | Status | Checkpoint |
|---|---|---|---|
| 0 | Project scaffold | Done (2026-12-14) | Go 1.27, `vault/` module, `vault version`/`serve`, `.gitignore`, CI job `vault-test` |
| 1 | SQLite metadata store & validation | Done (2026-12-14) | `vault/internal/store` — `buckets` & `objects` tables, validation, `ListObjectsV2` |
| 2 | Atomic blob storage engine | Done (2026-12-14) | `vault/internal/blob` — streaming SHA-256, atomic rename, size limit |
| 3 | HTTP API server (Buckets + Objects) | Done (2026-12-14) | `vault/internal/api` — `chi` router, bearer auth, bucket/object REST endpoints, blob GC |
| 4 | CLI client (`vault`) | Done (2026-12-14) | `vault/cmd/vault` + `vault/internal/client` — `bucket` & `object` subcommands, `README.md` |
| 5 | Security, quotas & E2E verification | Done (2026-12-14) | Total storage quota (`507`), traversal/auth/size tests, CLI E2E test, docs sweep |

---

## Phase 0 — Project Scaffold

**Goal:** Empty-but-building `vault/` Go module with CLI skeleton, auth token bootstrap, and CI job.

- [ ] 0.1 Initialize `vault/go.mod` (Go 1.27, `cobra`, `chi`, `modernc.org/sqlite`).
- [ ] 0.2 Add `vault/cmd/vault/` skeleton with `vault version` and `vault serve` (loopback `127.0.0.1:9000`, bearer token auto-generated at `~/.vault/token` with `0600` perms, `401` on unauthenticated requests).
- [ ] 0.3 Add `vault` build & test job to `.github/workflows/ci.yml` and update `.gitignore` (`vault/vault`, `vault/vault.exe`).
- [ ] 0.4 Update `docs/development.md` with Vault build/test commands.

**Verification:** `go vet ./... && go build ./... && go test ./...` passes inside `vault/`.

---

## Phase 1 — SQLite Metadata Store & Validation

**Goal:** Reliable, isolated bucket and object metadata in SQLite with strict input validation.

- [ ] 1.1 Implement bucket & key validation (`3–63` char lowercase/hyphen bucket names; non-empty UTF-8 keys `≤1024` bytes; reject `..`, null bytes, invalid characters).
- [ ] 1.2 Implement SQLite schema & migrations (`buckets` and `objects` tables with `PRIMARY KEY (bucket, key)` and foreign key constraint).
- [ ] 1.3 Implement store methods: `CreateBucket`, `ListBuckets`, `HeadBucket`, `DeleteBucket` (reject non-empty), `PutObjectMeta`, `GetObjectMeta`, `DeleteObjectMeta`, `ListObjectsV2` (prefix, delimiter, max-keys, continuation token).
- [ ] 1.4 Unit tests covering all validation rules, bucket isolation, non-empty bucket delete rejection, and `ListObjectsV2` prefix/delimiter pagination.

**Verification:** Store unit tests pass against an in-memory/temp SQLite DB.

---

## Phase 2 — Atomic Blob Storage Engine

**Goal:** Safe, streaming local disk storage decoupled from user-supplied keys.

- [ ] 2.1 Implement `BlobStore` (`Put` streaming from `io.Reader` to temp file, computing SHA-256 + byte size, atomic rename to content-addressed path `blobs/<2-char>/<sha256>`).
- [ ] 2.2 Implement `Open` (returns `io.ReadSeekCloser` for streaming downloads & `Range` support) and `Delete` (removes blob file).
- [ ] 2.3 Implement configurable max object size check during streaming (abort and clean up temp file if exceeded).
- [ ] 2.4 Unit tests for atomic writes, SHA-256 ETag accuracy, oversized upload cleanup, and missing-blob handling.

**Verification:** Blob engine unit tests pass with temp directories.

---

## Phase 3 — HTTP API Server (Buckets + Objects)

**Goal:** S3-compatible REST API wired to the metadata store and blob engine.

- [ ] 3.1 Wire `chi` router with bearer-token auth middleware and `/healthz`.
- [ ] 3.2 Implement bucket endpoints: `GET /` (list), `PUT /{bucket}` (create), `HEAD /{bucket}` (exists), `DELETE /{bucket}` (delete empty).
- [ ] 3.3 Implement object endpoints: `PUT /{bucket}/{key...}` (upload + overwrite cleanup), `GET /{bucket}/{key...}` (download with `Content-Type`, `Content-Length`, `ETag`, `Last-Modified`), `HEAD /{bucket}/{key...}`, `DELETE /{bucket}/{key...}` (delete meta + GC unreferenced blob).
- [ ] 3.4 Implement `GET /{bucket}?list-type=2` (`ListObjectsV2` with `prefix`, `delimiter`, `max-keys`, `continuation-token`).
- [ ] 3.5 Integration tests (`httptest`) covering full bucket/object lifecycle, `401` auth checks, `404`/`409` error responses, and overwriting/deleting objects without leaving orphan blobs.

**Verification:** API integration tests pass.

---

## Phase 4 — CLI Client (`vault`)

**Goal:** User-friendly CLI for managing Vault locally.

- [ ] 4.1 Implement `vault bucket create|list|delete`.
- [ ] 4.2 Implement `vault object put|get|list|head|delete` (supporting `--prefix`, `--delimiter`, `--output json|table`).
- [ ] 4.3 Add CLI tests for command parsing and output formatting.
- [ ] 4.4 Update `README.md` with Vault quickstart examples.

**Verification:** CLI tests pass; manual smoke test (`create` -> `put` -> `list` -> `get` -> `delete`).

---

## Phase 5 — Security, Quotas & E2E Verification

**Goal:** Harden Vault and verify end-to-end behavior.

- [ ] 5.1 Enforce total storage quota across all buckets (reject `PUT` with `507 Insufficient Storage` / `422` when quota exceeded).
- [ ] 5.2 Security tests: path traversal attempts (`../`, encoded `%2e%2e`), unauthenticated `401` on all routes, loopback-only default binding, oversized payload rejection.
- [ ] 5.3 End-to-end test: start `vault serve`, run CLI commands (and optionally AWS CLI `--endpoint-url` smoke check), verify data integrity via SHA-256.
- [ ] 5.4 Documentation sweep (`docs/features/vault/object-storage.md`, `docs/architecture/vault.md`, `docs/project.md`, `docs/architecture/overview.md`) to mark v1 implemented.
