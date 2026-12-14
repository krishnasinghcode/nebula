import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CreateWizard } from "./components/CreateWizard";
import type { Instance } from "./api/client";
import { InstanceTable } from "./components/InstanceTable";
import { VaultPanel } from "./components/VaultPanel";

const images = [{ id: "ubuntu-24.04", name: "Ubuntu 24.04 LTS", os: "ubuntu", description: "", size_estimate: "" }];
const types = [{ id: "orbit.micro", vcpu: 1, memory_mb: 1024, description: "1 vCPU / 1 GB" }];
const capacity = {
  host: { total_cpus: 4, total_memory_mb: 8192, schedulable_cpus: 3, schedulable_memory_mb: 6144 },
  used_cpus: 0,
  used_memory_mb: 0,
  instances: 0,
  max_instances: 5,
  quota_memory_mb: 8192,
  used_volume_mb: 0,
  quota_volume_mb: 20480,
  subnet: "172.28.0.0/16",
};

afterEach(() => vi.unstubAllGlobals());

describe("CreateWizard", () => {
  it("requires the trust-model acknowledgement before enabling submit", async () => {
    render(<CreateWizard images={images} types={types} keys={["dev"]} capacity={capacity} onCreated={() => {}} />);
    const submit = screen.getByTestId("create-submit") as HTMLButtonElement;
    expect(submit).toBeDisabled();
    await userEvent.click(screen.getByTestId("trust-ack"));
    expect(screen.getByRole("checkbox")).toBeChecked();
  });

  it("submits a create request and calls onCreated", async () => {
    const created = vi.fn();
    const post = vi.fn().mockResolvedValue({
      ok: true,
      status: 202,
      json: async () => ({ id: "orb-1", name: "web-1", state: "provisioning" }),
    });
    vi.stubGlobal("fetch", post);

    render(<CreateWizard images={images} types={types} keys={["dev"]} capacity={capacity} onCreated={created} />);
    await userEvent.type(screen.getByTestId("input-name"), "web-1");
    await userEvent.selectOptions(screen.getByTestId("input-image"), "ubuntu-24.04");
    await userEvent.selectOptions(screen.getByTestId("input-type"), "orbit.micro");
    await userEvent.click(screen.getByTestId("trust-ack"));
    await userEvent.click(screen.getByTestId("create-submit"));

    await waitFor(() => expect(created).toHaveBeenCalled());
    const [, init] = post.mock.calls[0];
    const body = JSON.parse(init.body);
    expect(body).toMatchObject({ name: "web-1", image_id: "ubuntu-24.04", type_id: "orbit.micro", key_id: "dev" });
  });

  it("surfaces API errors", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({
        ok: false,
        status: 422,
        text: async () => JSON.stringify({ error: { code: "validation_failed", message: "insufficient capacity" } }),
      }),
    );
    render(<CreateWizard images={images} types={types} keys={["dev"]} capacity={capacity} onCreated={() => {}} />);
    await userEvent.type(screen.getByTestId("input-name"), "web-1");
    await userEvent.selectOptions(screen.getByTestId("input-image"), "ubuntu-24.04");
    await userEvent.selectOptions(screen.getByTestId("input-type"), "orbit.micro");
    await userEvent.click(screen.getByTestId("trust-ack"));
    await userEvent.click(screen.getByTestId("create-submit"));
    await waitFor(() => expect(screen.getByTestId("create-error")).toHaveTextContent("insufficient capacity"));
  });
});

const rows: Instance[] = [
  { id: "orb-1", name: "web-1", state: "running", image_id: "ubuntu-24.04", type_id: "orbit.micro" },
  { id: "orb-2", name: "db-1", state: "stopped", image_id: "debian-12", type_id: "orbit.small" },
];

describe("InstanceTable", () => {
  it("renders one row per instance with its state", () => {
    render(<InstanceTable instances={rows} onSelect={() => {}} />);
    expect(screen.getByTestId("row-web-1")).toHaveTextContent("running");
    expect(screen.getByTestId("row-db-1")).toHaveTextContent("stopped");
  });

  it("calls onSelect when a row is clicked", async () => {
    const onSelect = vi.fn();
    render(<InstanceTable instances={rows} onSelect={onSelect} />);
    await userEvent.click(screen.getByTestId("row-web-1"));
    expect(onSelect).toHaveBeenCalledWith("orb-1");
  });

  it("hides terminated by default and filters by state", async () => {
    render(
      <InstanceTable
        instances={[...rows, { id: "orb-3", name: "dead-1", state: "terminated", image_id: "x", type_id: "y" }]}
        onSelect={() => {}}
      />,
    );
    expect(screen.queryByTestId("row-dead-1")).toBeNull();
    await userEvent.click(screen.getByTestId("filter-terminated"));
    expect(screen.queryByTestId("row-web-1")).toBeNull();
    expect(screen.getByTestId("row-dead-1")).toBeTruthy();
  });

  it("paginates five rows per page", async () => {
    const many: Instance[] = Array.from({ length: 7 }, (_, i) => ({
      id: `orb-${i}`,
      name: `svc-${i}`,
      state: "running",
      image_id: "ubuntu-24.04",
      type_id: "orbit.micro",
    }));
    render(<InstanceTable instances={many} onSelect={() => {}} />);
    expect(screen.getByTestId("row-svc-0")).toBeTruthy();
    expect(screen.queryByTestId("row-svc-5")).toBeNull();
    expect(screen.getByTestId("page-indicator")).toHaveTextContent("1 / 2");
    await userEvent.click(screen.getByTestId("page-next"));
    expect(screen.getByTestId("row-svc-5")).toBeTruthy();
    expect(screen.queryByTestId("row-svc-0")).toBeNull();
  });
});

describe("VaultPanel", () => {
  it("lists buckets, creates a bucket, and renders objects", async () => {
    const fetchMock = vi.fn().mockImplementation((url: string, init?: RequestInit) => {
      if (url === "/vault/" && (!init?.method || init.method === "GET")) {
        return Promise.resolve({
          ok: true,
          status: 200,
          json: async () => ({ buckets: [{ name: "media", created_at: "2026-12-14T10:00:00Z" }] }),
        });
      }
      if (url === "/vault/assets" && init?.method === "PUT") {
        return Promise.resolve({
          ok: true,
          status: 201,
          json: async () => ({ name: "assets", created_at: "2026-12-14T10:01:00Z" }),
        });
      }
      if (url.startsWith("/vault/media?") || url.startsWith("/vault/assets?")) {
        return Promise.resolve({
          ok: true,
          status: 200,
          json: async () => ({
            bucket: "media",
            max_keys: 1000,
            is_truncated: false,
            objects: [
              {
                bucket: "media",
                key: "logo.png",
                size: 2048,
                etag: "abcdef1234567890",
                content_type: "image/png",
                created_at: "2026-12-14T10:00:00Z",
                updated_at: "2026-12-14T10:00:00Z",
              },
            ],
          }),
        });
      }
      return Promise.resolve({ ok: false, status: 404, json: async () => ({ error: "not found" }) });
    });
    vi.stubGlobal("fetch", fetchMock);

    render(<VaultPanel />);

    await waitFor(() => expect(screen.getByTestId("vault-bucket-row-media")).toBeTruthy());
    await waitFor(() => expect(screen.getByTestId("vault-object-row-logo.png")).toBeTruthy());

    await userEvent.type(screen.getByTestId("vault-bucket-input"), "assets");
    await userEvent.click(screen.getByTestId("vault-bucket-create"));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/vault/assets",
        expect.objectContaining({ method: "PUT" }),
      ),
    );
  });
});
