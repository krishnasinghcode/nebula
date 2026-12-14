# Platform — Unified CLI & Service Lifecycle

> **Status: Implemented** — implemented in `nebula/` with unit and integration tests.

## 1. Overview

The **Nebula Control Plane (`nebula`)** provides a single-command developer experience for running and tearing down Nebula's local cloud services (`orbit`, `vault`, and future services) without leaving idle resource overhead or leftover files/containers.

## 2. Commands

- **`nebula up`**:
  - Initializes `~/.nebula/` and a shared bearer token (`~/.nebula/token`, `0600`).
  - Starts **Orbit** on `127.0.0.1:7420` (unless `--no-orbit` is set or Docker is unavailable when `--vault-only` is used).
  - Starts the **Vault lazy-start proxy** on `127.0.0.1:9000` (Vault's SQLite/blob engine only starts on first request and sleeps after `--vault-idle-timeout`).
  - Exposes a local control endpoint (`127.0.0.1:7400`) for `nebula status` and `nebula down`.
- **`nebula status`**: Reports whether the supervisor, Orbit, and Vault are `active`, `sleeping`, or `stopped`.
- **`nebula down`**: Gracefully shuts down the running `nebula up` supervisor and active services.
- **`nebula clean`**: Stops the supervisor (if running), removes all Nebula/Orbit Docker containers, `orbit-net` network, `orbit-*` volumes, and `~/.nebula/` directory.
- **`nebula version`**: Prints the CLI version.
