import { afterEach, describe, expect, it, vi } from "vitest";
import { api, restoreSession, setCSRFToken } from "./api";

afterEach(() => {
  vi.unstubAllGlobals();
  setCSRFToken("");
  document.cookie = "runwell_csrf=; Path=/; Max-Age=0; SameSite=Lax";
});

describe("session CSRF", () => {
  it("restores the CSRF token from the cookie without rotating it", async () => {
    document.cookie = "runwell_csrf=cookie-token; Path=/; SameSite=Lax";
    const fetchMock = vi.fn(async (input: RequestInfo) => {
      const path = String(input);
      if (path.endsWith("/api/v1/auth/me")) {
        return new Response(JSON.stringify({ id: "u1", email: "editor@runwell.local", global_role: "editor" }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
      throw new Error(`unexpected fetch ${path}`);
    });
    vi.stubGlobal("fetch", fetchMock);

    const user = await restoreSession();
    expect(user?.email).toBe("editor@runwell.local");
    expect(fetchMock.mock.calls.some(([path]) => String(path).endsWith("/api/v1/auth/csrf"))).toBe(false);
  });

  it("refreshes CSRF and retries an upload after a stale token", async () => {
    setCSRFToken("stale-token");
    const fetchMock = vi.fn(async (input: RequestInfo, init?: RequestInit) => {
      const path = String(input);
      if (path.endsWith("/api/v1/auth/csrf")) {
        return new Response(JSON.stringify({ csrf_token: "fresh-token" }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
      const token = new Headers(init?.headers).get("X-CSRF-Token");
      if (token === "stale-token") {
        return new Response(JSON.stringify({ error: { message: "CSRF token is missing or invalid" } }), {
          status: 403,
          headers: { "Content-Type": "application/json" },
        });
      }
      return new Response(JSON.stringify({ reused: false, status: "queued", job_id: "j1" }), {
        status: 202,
        headers: { "Content-Type": "application/json" },
      });
    });
    vi.stubGlobal("fetch", fetchMock);

    const body = await api<{ job_id: string }>("/api/v1/collections/c1/documents", {
      method: "POST",
      body: new FormData(),
    });
    expect(body.job_id).toBe("j1");
    expect(fetchMock.mock.calls.some(([path]) => String(path).endsWith("/api/v1/auth/csrf"))).toBe(true);
  });

  it("sends the current CSRF cookie when memory still has a stale token", async () => {
    setCSRFToken("stale-token");
    document.cookie = "runwell_csrf=fresh-cookie; Path=/; SameSite=Lax";
    const fetchMock = vi.fn(async (_input: RequestInfo, init?: RequestInit) => {
      const token = new Headers(init?.headers).get("X-CSRF-Token");
      if (token !== "fresh-cookie") {
        return new Response(JSON.stringify({ error: { message: "CSRF token is missing or invalid" } }), {
          status: 403,
          headers: { "Content-Type": "application/json" },
        });
      }
      return new Response(JSON.stringify({ reused: false, status: "queued", job_id: "j2" }), {
        status: 202,
        headers: { "Content-Type": "application/json" },
      });
    });
    vi.stubGlobal("fetch", fetchMock);

    const body = await api<{ job_id: string }>("/api/v1/collections/c1/documents", {
      method: "POST",
      body: new FormData(),
    });
    expect(body.job_id).toBe("j2");
    expect(fetchMock.mock.calls.some(([path]) => String(path).endsWith("/api/v1/auth/csrf"))).toBe(false);
  });
});
