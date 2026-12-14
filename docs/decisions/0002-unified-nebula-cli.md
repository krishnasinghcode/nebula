# ADR-0002: Unified `nebula` CLI, `~/.nebula/` Layout, and Lazy-Start Services

- **Status:** Accepted
- **Date:** 2026-12-14

## Context

Nebula started with two independent service modules: `orbit/` (compute) and `vault/` (object storage). Running them separately required starting multiple servers, managing separate data directories (`~/.orbit/`, `~/.vault/`), and cleaning up Docker resources manually.

Users expect a single, simple local cloud experience: one command to start, on-demand resource usage so idle services do not slow down their machine, and one command to tear down everything without leaving residue.

## Decision

1. **Go Workspace (`go.work`):** Link `./nebula`, `./orbit`, and `./vault` in a root `go.work` file while keeping each service module cleanly separated.
2. **Unified `nebula` CLI (`nebula/cmd/nebula`):**
   - `nebula up` starts the unified control plane supervisor (`127.0.0.1:7420` for Orbit, `127.0.0.1:9000` for Vault).
   - `nebula status` reports live service states (`active`, `sleeping`, `stopped`).
   - `nebula down` gracefully stops running services.
   - `nebula clean` removes all Nebula/Orbit Docker containers, networks (`orbit-net`), volumes (`orbit-*`), and `~/.nebula/` data so zero residue remains.
3. **Consolidated State (`~/.nebula/`):** Store the shared bearer token (`~/.nebula/token`) and per-service state (`~/.nebula/orbit/`, `~/.nebula/vault/`) under one directory.
4. **Lazy-Start ("Scale-to-Zero") Vault:** The supervisor holds `:9000` with minimal overhead and only initializes Vault's SQLite/blob engine when a request arrives, shutting it down after an idle timeout.

## Consequences

- Existing `orbit` and `vault` standalone CLIs continue to work unchanged.
- `orbit/pkg/service` and `vault/pkg/service` expose minimal, clean embeddable entrypoints for the `nebula` supervisor.
- Future services (e.g., managed databases, secrets) plug into the same `nebula` supervisor and lazy-start pattern.
