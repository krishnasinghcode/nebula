# Nebula Vault — Usage Guide

This guide walks through using **Nebula Vault** (local S3-compatible object storage) via the unified `nebula` CLI, the standalone `vault` CLI, and the Nebula Dashboard.

## 1. Starting Vault

### Option A: Unified `nebula up` (Recommended)
Starts Orbit, lazy-start Vault (`127.0.0.1:9000`), and the Dashboard (`127.0.0.1:3000`):
```sh
go run ./nebula/cmd/nebula up
```
- If Docker is not running and you only want Vault: `go run ./nebula/cmd/nebula up --no-orbit`
- Token is stored at `~/.nebula/token`.
- Vault starts lazily on the first request and sleeps after 5 minutes of inactivity.

### Option B: Standalone `vault serve`
```sh
cd vault && go build ./cmd/vault
./vault serve   # listens on 127.0.0.1:9000, token at ~/.vault/token
```

## 2. Managing Buckets & Objects (CLI)

```sh
# Create and list buckets
./vault bucket create media
./vault bucket list

# Upload, list, download, and delete objects
./vault object put media docs/hello.txt ./hello.txt
./vault object list media --delimiter /
./vault object get media docs/hello.txt ./downloaded.txt
./vault object head media docs/hello.txt
./vault object delete media docs/hello.txt

# Delete empty bucket
./vault bucket delete media
```

If running via `nebula up`, pass `--token $(cat ~/.nebula/token)` (or copy `~/.nebula/token` to `~/.vault/token`).

## 3. Using the Dashboard

Open `http://127.0.0.1:3000` (started by `nebula up`), paste your token, and click **Vault** in the top bar to create/delete buckets, upload/download objects, and filter by prefix.
