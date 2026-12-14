# Vault Dashboard — Integration Plan

Related: [dashboard-design.md](../../orbit/design/dashboard-design.md) · [object-storage.md](../object-storage.md)

## Goal

Merge **Nebula Vault** (object storage) into the existing `orbit/dashboard/` console so users manage both **Orbit** (compute) and **Vault** (object storage) from one unified UI, strictly following [dashboard-design.md](../../orbit/design/dashboard-design.md).

## Checklist

- [x] **1. Vite Proxy & API Client**
  - Proxy `/vault` → `http://127.0.0.1:9000` (stripping `/vault` prefix) in `orbit/dashboard/vite.config.ts`.
  - Create `orbit/dashboard/src/api/vaultClient.ts` for `listBuckets`, `createBucket`, `deleteBucket`, `listObjects`, `putObject`, `getObjectUrl`/`downloadObject`, `deleteObject` using the stored bearer token.
- [x] **2. `VaultPanel` Component (`orbit/dashboard/src/components/VaultPanel.tsx`)**
  - Uses only semantic Orbit design tokens (`bg-panel`, `border-line`, `text-ink`, `text-dim`, `text-brand`, `.console-input`, `.btn-primary`, `.btn-danger`, `.th-label`).
  - **Buckets section:** Create bucket form, bucket table with click-to-select, delete empty bucket with `confirm()`, and `ⓘ` help popover.
  - **Objects section:** Prefix filter + `/` delimiter toggle, file upload (`PUT`) with optional key override, object + common-prefix table with 5-row pagination, download, and delete (`confirm()`).
  - Surface all confirmations and errors through the existing `toast()` bus.
- [x] **3. Unified Top Bar (`orbit/dashboard/src/App.tsx`)**
  - Update wordmark to `NEBULA` and add a clean service switcher (`Orbit` | `Vault`) in the top bar.
  - Show Orbit capacity meters when `Orbit` is active; show Vault storage summary when `Vault` is active.
- [x] **4. Tests & Verification**
  - Add Vitest + Testing Library tests in `orbit/dashboard/src/app.test.tsx` covering switching to Vault, creating/listing/deleting buckets, and uploading/listing/deleting objects.
  - Verify `npm run build` and `npm test` pass cleanly.
