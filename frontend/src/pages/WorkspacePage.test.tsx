import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { WorkspacePage } from "./WorkspacePage";

afterEach(() => {
  vi.unstubAllGlobals();
});

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

describe("WorkspacePage", () => {
  it("shows a profile icon and keeps the signed-in identity available", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo) => {
        const path = String(input);
        if (path.endsWith("/api/v1/collections")) {
          return json({ collections: [{ id: "c1", slug: "support-runbooks", name: "Support Runbooks" }] });
        }
        if (path.includes("/documents")) {
          return json({ documents: [] });
        }
        if (path.includes("/conversations")) {
          return json({ conversations: [] });
        }
        return json({});
      }),
    );

    render(
      <WorkspacePage user={{ id: "u1", email: "editor@runwell.local", global_role: "editor" }} onLogout={() => undefined} />,
    );

    expect(await screen.findByRole("button", { name: "Profile for editor@runwell.local" })).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Support Runbooks" })).toBeTruthy();
    expect(screen.queryByText("editor@runwell.local · editor")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Profile for editor@runwell.local" }));
    expect(screen.getByText("editor@runwell.local")).toBeTruthy();
    expect(screen.getByText("editor")).toBeTruthy();
  });

  it("asks for a file when upload is submitted empty", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo) => {
        const path = String(input);
        if (path.endsWith("/api/v1/collections")) {
          return json({ collections: [{ id: "c1", slug: "support-runbooks", name: "Support Runbooks" }] });
        }
        if (path.includes("/documents")) {
          return json({ documents: [] });
        }
        if (path.includes("/conversations")) {
          return json({ conversations: [] });
        }
        return json({});
      }),
    );

    render(
      <WorkspacePage user={{ id: "u1", email: "editor@runwell.local", global_role: "editor" }} onLogout={() => undefined} />,
    );

    expect(await screen.findByRole("button", { name: "Support Runbooks" })).toBeTruthy();
    const upload = await screen.findByRole("button", { name: "Upload" });
    expect(upload).toHaveProperty("disabled", false);
    fireEvent.submit(upload.closest("form") as HTMLFormElement);
    expect(await screen.findByText("Choose a file before uploading.")).toBeTruthy();
  });

  it("rejects a disallowed file type before upload", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo, _init?: RequestInit) => {
      const path = String(input);
      if (path.endsWith("/api/v1/collections")) {
        return json({ collections: [{ id: "c1", slug: "support-runbooks", name: "Support Runbooks" }] });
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

    render(
      <WorkspacePage user={{ id: "u1", email: "editor@runwell.local", global_role: "editor" }} onLogout={() => undefined} />,
    );

    expect(await screen.findByRole("button", { name: "Support Runbooks" })).toBeTruthy();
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
        return json({ collections: [{ id: "c1", slug: "support-runbooks", name: "Support Runbooks" }] });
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

    render(
      <WorkspacePage user={{ id: "u1", email: "editor@runwell.local", global_role: "editor" }} onLogout={() => undefined} />,
    );

    expect(await screen.findByRole("button", { name: "Support Runbooks" })).toBeTruthy();
    const input = screen.getByLabelText("Runbook file") as HTMLInputElement;
    const file = new File(["Restart the worker after a queue stall.\n"], "queue-stall.md", { type: "text/markdown" });
    fireEvent.change(input, { target: { files: [file] } });
    expect(screen.getByText("queue-stall.md")).toBeTruthy();
    fireEvent.submit(screen.getByRole("button", { name: "Upload" }).closest("form") as HTMLFormElement);

    expect(await screen.findByText("Checksum matched an existing version.")).toBeTruthy();
    expect(await screen.findByRole("button", { name: "queue-stall.md" })).toBeTruthy();
    expect(fetchMock.mock.calls.some(([path, init]) => String(path).endsWith("/documents") && init?.method === "POST")).toBe(true);
  });
});
