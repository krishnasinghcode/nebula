import { useCallback, useEffect, useState } from "react";
import { vaultApi, type VaultBucket, type VaultListResult } from "../api/vaultClient";
import { Info, InfoList } from "./Info";
import { toast } from "./Toast";

const PAGE_SIZE = 5;

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

export function VaultPanel() {
  const [buckets, setBuckets] = useState<VaultBucket[]>([]);
  const [bucketsErr, setBucketsErr] = useState<string | null>(null);
  const [newBucket, setNewBucket] = useState("");
  const [creatingBucket, setCreatingBucket] = useState(false);

  const [selectedBucket, setSelectedBucket] = useState<string | null>(null);
  const [prefix, setPrefix] = useState("");
  const [useDelimiter, setUseDelimiter] = useState(true);
  const [listData, setListData] = useState<VaultListResult | null>(null);
  const [page, setPage] = useState(0);

  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [uploadKey, setUploadKey] = useState("");
  const [uploading, setUploading] = useState(false);

  const refreshBuckets = useCallback(async () => {
    try {
      const list = await vaultApi.listBuckets();
      setBuckets(list);
      setBucketsErr(null);
      setSelectedBucket((cur) => {
        if (cur && list.some((b) => b.name === cur)) return cur;
        return list[0]?.name ?? null;
      });
    } catch (e) {
      setBucketsErr(e instanceof Error ? e.message : "Vault unreachable");
    }
  }, []);

  const refreshObjects = useCallback(async () => {
    if (!selectedBucket) {
      setListData(null);
      return;
    }
    try {
      const res = await vaultApi.listObjects(selectedBucket, prefix, useDelimiter ? "/" : "");
      setListData(res);
    } catch (e) {
      toast(e instanceof Error ? e.message : "Failed to list objects");
    }
  }, [selectedBucket, prefix, useDelimiter]);

  useEffect(() => {
    void refreshBuckets();
  }, [refreshBuckets]);

  useEffect(() => {
    setPage(0);
    void refreshObjects();
  }, [refreshObjects]);

  async function handleCreateBucket(e: React.FormEvent) {
    e.preventDefault();
    const name = newBucket.trim();
    if (!name) return;
    setCreatingBucket(true);
    try {
      await vaultApi.createBucket(name);
      setNewBucket("");
      toast(`Created bucket ${name}`, "success");
      await refreshBuckets();
      setSelectedBucket(name);
    } catch (err) {
      toast(err instanceof Error ? err.message : "Failed to create bucket");
    } finally {
      setCreatingBucket(false);
    }
  }

  async function handleDeleteBucket(name: string) {
    if (!confirm(`Delete bucket "${name}"? Only empty buckets can be deleted.`)) return;
    try {
      await vaultApi.deleteBucket(name);
      toast(`Deleted bucket ${name}`, "success");
      await refreshBuckets();
    } catch (err) {
      toast(err instanceof Error ? err.message : "Failed to delete bucket");
    }
  }

  async function handleUpload(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedBucket || !uploadFile) return;
    const key = (uploadKey.trim() || uploadFile.name).replace(/^\/+/, "");
    setUploading(true);
    try {
      await vaultApi.putObject(selectedBucket, key, uploadFile);
      toast(`Uploaded ${selectedBucket}/${key}`, "success");
      setUploadFile(null);
      setUploadKey("");
      await refreshObjects();
    } catch (err) {
      toast(err instanceof Error ? err.message : "Upload failed");
    } finally {
      setUploading(false);
    }
  }

  async function handleDeleteObject(key: string) {
    if (!selectedBucket) return;
    if (!confirm(`Delete object "${selectedBucket}/${key}"?`)) return;
    try {
      await vaultApi.deleteObject(selectedBucket, key);
      toast(`Deleted ${key}`, "success");
      await refreshObjects();
    } catch (err) {
      toast(err instanceof Error ? err.message : "Delete failed");
    }
  }

  const objects = listData?.objects ?? [];
  const prefixes = listData?.common_prefixes ?? [];
  const totalPages = Math.max(1, Math.ceil(objects.length / PAGE_SIZE));
  const safePage = Math.min(page, totalPages - 1);
  const pageRows = objects.slice(safePage * PAGE_SIZE, (safePage + 1) * PAGE_SIZE);

  return (
    <div className="space-y-6" data-testid="vault-panel">
      {/* Buckets panel */}
      <section className="rounded-lg border border-line bg-panel">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-3">
          <div className="flex items-center">
            <h2 className="text-[11px] font-semibold uppercase tracking-wider text-dim">Vault Buckets</h2>
            <Info brief="Isolated object storage namespaces backed by SQLite metadata and content-addressed blobs.">
              <InfoList
                items={[
                  ["Naming", "3–63 lowercase letters, digits, or hyphens."],
                  ["Deletion", "Buckets must be empty before deleting."],
                  ["Lifecycle", "Under nebula up, Vault starts lazily on first request."],
                ]}
              />
            </Info>
          </div>
          <form onSubmit={handleCreateBucket} className="flex items-center gap-2">
            <input
              className="console-input w-48 font-mono"
              placeholder="new-bucket-name"
              value={newBucket}
              onChange={(e) => setNewBucket(e.target.value)}
              data-testid="vault-bucket-input"
              required
            />
            <button type="submit" disabled={creatingBucket} className="btn-primary" data-testid="vault-bucket-create">
              {creatingBucket ? "Creating..." : "Create bucket"}
            </button>
          </form>
        </div>

        {bucketsErr ? (
          <div className="px-4 py-6 text-center text-sm text-bad" data-testid="vault-error">
            Vault unreachable ({bucketsErr}). Start <code className="font-mono">nebula up</code> or{" "}
            <code className="font-mono">vault serve</code>.
          </div>
        ) : buckets.length === 0 ? (
          <div className="px-4 py-6 text-center text-sm text-dim">No buckets. Create one above.</div>
        ) : (
          <table className="w-full text-left text-sm">
            <thead>
              <tr className="border-b border-line">
                <th className="th-label px-4 py-2">Bucket</th>
                <th className="th-label px-4 py-2">Created</th>
                <th className="th-label px-4 py-2 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {buckets.map((b) => {
                const active = b.name === selectedBucket;
                return (
                  <tr
                    key={b.name}
                    onClick={() => setSelectedBucket(b.name)}
                    className={`cursor-pointer border-b border-line last:border-b-0 ${active ? "bg-hover" : "hover:bg-hover"}`}
                    data-testid={`vault-bucket-row-${b.name}`}
                  >
                    <td className="px-4 py-2 font-mono font-medium text-ink">
                      {b.name}
                      {active && <span className="ml-2 text-[11px] font-sans text-brand">selected</span>}
                    </td>
                    <td className="px-4 py-2 font-mono text-xs text-dim">{b.created_at.slice(0, 19).replace("T", " ")}</td>
                    <td className="px-4 py-2 text-right">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          void handleDeleteBucket(b.name);
                        }}
                        className="btn-danger px-2 py-0.5 text-xs"
                        data-testid={`vault-bucket-delete-${b.name}`}
                      >
                        Delete
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </section>

      {/* Objects panel */}
      {selectedBucket && (
        <section className="rounded-lg border border-line bg-panel" data-testid="vault-objects-panel">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-4 py-3">
            <div className="flex items-center gap-2">
              <h2 className="text-[11px] font-semibold uppercase tracking-wider text-dim">
                Objects — <span className="font-mono text-ink">{selectedBucket}</span>
              </h2>
              <Info brief="Flat key-value object storage with simulated folder prefixes and SHA-256 ETags.">
                <InfoList
                  items={[
                    ["Storage", "Uploads stream atomically and deduplicate by SHA-256."],
                    ["Prefixes", "Prefix + '/' delimiter groups keys into clickable prefixes."],
                  ]}
                />
              </Info>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <input
                className="console-input w-44 font-mono text-xs"
                placeholder="prefix (e.g. docs/)"
                value={prefix}
                onChange={(e) => setPrefix(e.target.value)}
                data-testid="vault-prefix-input"
              />
              {prefix && (
                <button
                  type="button"
                  onClick={() => setPrefix("")}
                  className="rounded border border-line px-2 py-1 text-xs text-dim hover:bg-hover hover:text-ink"
                >
                  Clear
                </button>
              )}
              <label className="flex items-center gap-1.5 text-xs text-dim">
                <input
                  type="checkbox"
                  checked={useDelimiter}
                  onChange={(e) => setUseDelimiter(e.target.checked)}
                />
                Group by <code className="font-mono">/</code>
              </label>
            </div>
          </div>

          {/* Upload bar */}
          <form onSubmit={handleUpload} className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
            <input
              type="file"
              onChange={(e) => {
                const f = e.target.files?.[0] ?? null;
                setUploadFile(f);
                if (f && !uploadKey) setUploadKey(prefix + f.name);
              }}
              className="text-xs text-dim file:mr-2 file:rounded file:border file:border-line file:bg-bg file:px-2 file:py-1 file:text-xs file:text-ink hover:file:bg-hover"
              data-testid="vault-object-file"
            />
            <input
              className="console-input flex-1 min-w-[180px] font-mono text-xs"
              placeholder="object key (e.g. backups/db.tar.gz)"
              value={uploadKey}
              onChange={(e) => setUploadKey(e.target.value)}
              data-testid="vault-object-key"
            />
            <button
              type="submit"
              disabled={!uploadFile || uploading}
              className="btn-primary"
              data-testid="vault-object-upload"
            >
              {uploading ? "Uploading..." : "Upload"}
            </button>
          </form>

          {/* Table */}
          {prefixes.length === 0 && objects.length === 0 ? (
            <div className="px-4 py-6 text-center text-sm text-dim">No objects in this view.</div>
          ) : (
            <table className="w-full text-left text-sm">
              <thead>
                <tr className="border-b border-line">
                  <th className="th-label px-4 py-2">Key / Prefix</th>
                  <th className="th-label px-4 py-2">Size</th>
                  <th className="th-label px-4 py-2">ETag</th>
                  <th className="th-label px-4 py-2">Updated</th>
                  <th className="th-label px-4 py-2 text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {prefixes.map((cp) => (
                  <tr
                    key={cp}
                    onClick={() => setPrefix(cp)}
                    className="cursor-pointer border-b border-line hover:bg-hover"
                    data-testid={`vault-prefix-row-${cp}`}
                  >
                    <td className="px-4 py-2 font-mono text-brand">{cp}</td>
                    <td className="px-4 py-2 font-mono text-xs text-dim">—</td>
                    <td className="px-4 py-2 font-mono text-xs text-dim">—</td>
                    <td className="px-4 py-2 font-mono text-xs text-dim">—</td>
                    <td className="px-4 py-2 text-right text-xs text-dim">open</td>
                  </tr>
                ))}
                {pageRows.map((o) => (
                  <tr
                    key={o.key}
                    className="border-b border-line last:border-b-0 hover:bg-hover"
                    data-testid={`vault-object-row-${o.key}`}
                  >
                    <td className="px-4 py-2 font-mono text-ink">{o.key}</td>
                    <td className="px-4 py-2 font-mono text-xs text-dim">{formatBytes(o.size)}</td>
                    <td className="px-4 py-2 font-mono text-xs text-dim">{o.etag.slice(0, 12)}</td>
                    <td className="px-4 py-2 font-mono text-xs text-dim">
                      {o.updated_at.slice(0, 19).replace("T", " ")}
                    </td>
                    <td className="px-4 py-2 text-right space-x-2">
                      <button
                        type="button"
                        onClick={() => void vaultApi.downloadObject(selectedBucket, o.key).catch((e) => toast(e.message))}
                        className="rounded border border-line px-2 py-0.5 text-xs hover:bg-hover"
                        data-testid={`vault-object-download-${o.key}`}
                      >
                        Download
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleDeleteObject(o.key)}
                        className="btn-danger px-2 py-0.5 text-xs"
                        data-testid={`vault-object-delete-${o.key}`}
                      >
                        Delete
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}

          {totalPages > 1 && (
            <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-2 text-xs text-dim">
              <button
                type="button"
                disabled={safePage === 0}
                onClick={() => setPage((p) => Math.max(0, p - 1))}
                className="rounded border border-line px-2 py-0.5 hover:bg-hover disabled:opacity-40"
                data-testid="vault-page-prev"
              >
                Prev
              </button>
              <span className="font-mono" data-testid="vault-page-indicator">
                {safePage + 1} / {totalPages}
              </span>
              <button
                type="button"
                disabled={safePage >= totalPages - 1}
                onClick={() => setPage((p) => Math.min(totalPages - 1, p + 1))}
                className="rounded border border-line px-2 py-0.5 hover:bg-hover disabled:opacity-40"
                data-testid="vault-page-next"
              >
                Next
              </button>
            </div>
          )}
        </section>
      )}
    </div>
  );
}
