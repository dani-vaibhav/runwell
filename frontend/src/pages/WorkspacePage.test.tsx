import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { WorkspacePage } from "./WorkspacePage";

afterEach(() => {
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function renderWorkspace(role = "editor") {
  return render(
    <MemoryRouter>
      <WorkspacePage user={{ id: "u1", email: `${role}@runwell.local`, global_role: role }} onLogout={() => undefined} />
    </MemoryRouter>,
  );
}

function stubCollections(collections: unknown[], documents: unknown[] = []) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo) => {
      const path = String(input);
      if (path.endsWith("/api/v1/collections")) {
        return json({ collections });
      }
      if (path.includes("/documents")) {
        return json({ documents });
      }
      if (path.includes("/conversations")) {
        return json({ conversations: [] });
      }
      return json({});
    }),
  );
}

describe("WorkspacePage", () => {
  it("shows a profile icon and keeps the signed-in identity available", async () => {
    stubCollections([{ id: "c1", slug: "support-runbooks", name: "Support Runbooks", document_count: 0 }]);
    renderWorkspace();

    expect(await screen.findByRole("button", { name: "Profile for editor@runwell.local" })).toBeTruthy();
    expect(await screen.findByRole("treeitem", { name: "Support Runbooks (0)" })).toBeTruthy();
    expect(screen.queryByText("editor@runwell.local · editor")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Profile for editor@runwell.local" }));
    expect(screen.getByText("editor@runwell.local")).toBeTruthy();
    expect(screen.getByText("editor")).toBeTruthy();
  });

  it("asks for a file when upload is submitted empty", async () => {
    stubCollections([{ id: "c1", slug: "support-runbooks", name: "Support Runbooks", document_count: 0 }]);
    renderWorkspace();

    expect(await screen.findByRole("treeitem", { name: "Support Runbooks (0)" })).toBeTruthy();
    const upload = await screen.findByRole("button", { name: "Upload" });
    expect(upload).toHaveProperty("disabled", false);
    fireEvent.submit(upload.closest("form") as HTMLFormElement);
    expect(await screen.findByText("Choose a file before uploading.")).toBeTruthy();
  });

  it("rejects a disallowed file type before upload", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo, _init?: RequestInit) => {
      const path = String(input);
      if (path.endsWith("/api/v1/collections")) {
        return json({ collections: [{ id: "c1", slug: "support-runbooks", name: "Support Runbooks", document_count: 0 }] });
      }
      if (path.includes("/documents")) {
        return json({ documents: [] });
      }
      if (path.includes("/conversations")) {
        return json({ conversations: [] });
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    renderWorkspace();

    expect(await screen.findByRole("treeitem", { name: "Support Runbooks (0)" })).toBeTruthy();
    const input = screen.getByLabelText("Runbook file") as HTMLInputElement;
    const file = new File(["%PDF-1.4"], "runbook.pdf", { type: "application/pdf" });
    fireEvent.change(input, { target: { files: [file] } });
    expect(await screen.findByText("Use a .txt, .md, .csv, .log, .json, .png, or .jpg runbook.")).toBeTruthy();
    fireEvent.submit(screen.getByRole("button", { name: "Upload" }).closest("form") as HTMLFormElement);
    expect(fetchMock.mock.calls.some(([path, init]) => String(path).endsWith("/documents") && init?.method === "POST")).toBe(false);
  });

  it("uploads a selected runbook into the active collection", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo, init?: RequestInit) => {
      const path = String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (path.endsWith("/api/v1/collections")) {
        return json({ collections: [{ id: "c1", slug: "support-runbooks", name: "Support Runbooks", document_count: 0 }] });
      }
      if (method === "POST" && path.endsWith("/documents")) {
        return json({ reused: true, status: "ready", document_id: "d1" });
      }
      if (path.includes("/documents")) {
        return json({
          documents: fetchMock.mock.calls.some(([called, calledInit]) => String(called).endsWith("/documents") && calledInit?.method === "POST")
            ? [{ id: "d1", collection_id: "c1", filename: "queue-stall.md" }]
            : [],
        });
      }
      if (path.includes("/conversations")) {
        return json({ conversations: [] });
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    renderWorkspace();

    expect(await screen.findByRole("treeitem", { name: "Support Runbooks (0)" })).toBeTruthy();
    const input = screen.getByLabelText("Runbook file") as HTMLInputElement;
    const file = new File(["Restart the worker after a queue stall.\n"], "queue-stall.md", { type: "text/markdown" });
    fireEvent.change(input, { target: { files: [file] } });
    expect(screen.getByText("queue-stall.md")).toBeTruthy();
    fireEvent.submit(screen.getByRole("button", { name: "Upload" }).closest("form") as HTMLFormElement);

    expect(await screen.findByText("Checksum matched an existing version.")).toBeTruthy();
    expect((await screen.findAllByRole("button", { name: "queue-stall.md" })).length).toBeGreaterThan(0);
    expect(fetchMock.mock.calls.some(([path, init]) => String(path).endsWith("/documents") && init?.method === "POST")).toBe(true);
  });

  it("creates, renames, and deletes a collection from the folder sidebar", async () => {
    let collections = [{ id: "c1", slug: "support-runbooks", name: "Support Runbooks", document_count: 1 }];
    const fetchMock = vi.fn(async (input: RequestInfo, init?: RequestInit) => {
      const path = String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (path.endsWith("/api/v1/collections") && method === "GET") {
        return json({ collections });
      }
      if (path.endsWith("/api/v1/collections") && method === "POST") {
        collections = [...collections, { id: "c2", slug: "incident-reports", name: "Incident Reports", document_count: 0 }];
        return json(collections[1], 201);
      }
      if (path.endsWith("/api/v1/collections/c2") && method === "PATCH") {
        collections = collections.map((collection) => (collection.id === "c2" ? { ...collection, name: "Architecture Documents" } : collection));
        return json(collections.find((collection) => collection.id === "c2"));
      }
      if (path.endsWith("/api/v1/collections/c2") && method === "DELETE") {
        collections = collections.filter((collection) => collection.id !== "c2");
        return new Response(null, { status: 204 });
      }
      if (path.includes("/documents")) {
        return json({ documents: path.includes("/c1/") ? [{ id: "d1", collection_id: "c1", filename: "checkout-failover.md" }] : [] });
      }
      if (path.includes("/conversations")) {
        return json({ conversations: [] });
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    renderWorkspace();

    expect(await screen.findByRole("treeitem", { name: "Support Runbooks (1)" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "+ New Collection" }));
    fireEvent.change(screen.getByLabelText("Collection name"), { target: { value: "Incident Reports" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    expect(await screen.findByRole("treeitem", { name: "Incident Reports (0)" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Actions for Incident Reports" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Rename" }));
    fireEvent.change(screen.getByLabelText("Collection name"), { target: { value: "Architecture Documents" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("treeitem", { name: "Architecture Documents (0)" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Actions for Architecture Documents" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    expect(screen.getByRole("dialog", { name: "Delete collection" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Delete collection" }));
    expect(await screen.findByRole("treeitem", { name: "Support Runbooks (1)" })).toBeTruthy();
    expect(screen.queryByRole("treeitem", { name: "Architecture Documents (0)" })).toBeNull();
  });
});
