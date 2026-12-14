export interface VaultBucket {
  name: string;
  created_at: string;
}

export interface VaultObject {
  bucket: string;
  key: string;
  size: number;
  etag: string;
  content_type: string;
  created_at: string;
  updated_at: string;
}

export interface VaultListResult {
  bucket: string;
  prefix?: string;
  delimiter?: string;
  max_keys: number;
  is_truncated: boolean;
  next_continuation_token?: string;
  objects: VaultObject[];
  common_prefixes?: string[];
}

function getVaultToken(): string {
  return localStorage.getItem("vault-token") || localStorage.getItem("orbit-token") || "";
}

async function vaultReq<T>(method: string, path: string, body?: BodyInit, contentType?: string): Promise<T> {
  const headers: Record<string, string> = {
    Authorization: `Bearer ${getVaultToken()}`,
  };
  if (contentType) {
    headers["Content-Type"] = contentType;
  }
  const res = await fetch(`/vault${path}`, { method, headers, body });
  if (!res.ok) {
    const errBody = await res.json().catch(() => ({}));
    const msg = (errBody as { error?: string }).error ?? `Vault API error ${res.status}`;
    throw new Error(msg);
  }
  if (res.status === 204) return undefined as T;
  return res.json() as Promise<T>;
}

export const vaultApi = {
  listBuckets: async (): Promise<VaultBucket[]> => {
    const res = await vaultReq<{ buckets: VaultBucket[] }>("GET", "/");
    return res.buckets ?? [];
  },
  createBucket: (name: string) => vaultReq<VaultBucket>("PUT", `/${encodeURIComponent(name)}`),
  deleteBucket: (name: string) => vaultReq<void>("DELETE", `/${encodeURIComponent(name)}`),
  listObjects: (bucket: string, prefix = "", delimiter = "") => {
    const q = new URLSearchParams({ "list-type": "2" });
    if (prefix) q.set("prefix", prefix);
    if (delimiter) q.set("delimiter", delimiter);
    return vaultReq<VaultListResult>("GET", `/${encodeURIComponent(bucket)}?${q.toString()}`);
  },
  putObject: (bucket: string, key: string, file: File) => {
    const cleanKey = key.replace(/^\/+/, "");
    return vaultReq<VaultObject>(
      "PUT",
      `/${encodeURIComponent(bucket)}/${cleanKey}`,
      file,
      file.type || "application/octet-stream",
    );
  },
  downloadObject: async (bucket: string, key: string) => {
    const cleanKey = key.replace(/^\/+/, "");
    const res = await fetch(`/vault/${encodeURIComponent(bucket)}/${cleanKey}`, {
      headers: { Authorization: `Bearer ${getVaultToken()}` },
    });
    if (!res.ok) {
      throw new Error(`Download failed (${res.status})`);
    }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = cleanKey.split("/").pop() || "object";
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  },
  deleteObject: (bucket: string, key: string) => {
    const cleanKey = key.replace(/^\/+/, "");
    return vaultReq<void>("DELETE", `/${encodeURIComponent(bucket)}/${cleanKey}`);
  },
};
