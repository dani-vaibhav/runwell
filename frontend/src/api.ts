export type User = {
  id: string;
  email: string;
  global_role: string;
};

export type Collection = {
  id: string;
  slug: string;
  name: string;
  document_count?: number;
};

export type DocumentSummary = {
  id: string;
  collection_id: string;
  filename: string;
  current_ready_version_id?: string;
};

export type DocumentVersion = {
  id: string;
  document_id: string;
  collection_id: string;
  version_number: number;
  checksum_sha256: string;
  filename: string;
  content_type: string;
  status: string;
};

export type Citation = {
  chunk_id: string;
  document_id?: string;
  version_id?: string;
  filename?: string;
  content?: string;
  score: number;
};

export type Message = {
  id: string;
  conversation_id: string;
  role: string;
  content: string;
  citations?: Citation[];
};

export type Conversation = {
  id: string;
  user_id: string;
  collection_id: string;
  title: string;
};

export type IndexInfo = {
  id: string;
  provider: string;
  model: string;
  dimensions: number;
  preprocess_version: string;
  status: string;
};

export type EvalReport = {
  precision: number;
  recall: number;
  citation_correctness: number;
  relevance: number;
  hallucination_rate: number;
  latency_ms: number;
};

const csrfCookieName = "runwell_csrf";

let csrfToken = "";

export function setCSRFToken(token: string) {
  csrfToken = token;
  if (typeof document === "undefined") {
    return;
  }
  if (token) {
    document.cookie = `${csrfCookieName}=${encodeURIComponent(token)}; Path=/; SameSite=Lax`;
    return;
  }
  document.cookie = `${csrfCookieName}=; Path=/; Max-Age=0; SameSite=Lax`;
}

export function getCSRFToken() {
  return csrfToken;
}

function readCSRFCookie() {
  if (typeof document === "undefined") {
    return "";
  }
  const match = document.cookie.match(/(?:^|; )runwell_csrf=([^;]*)/);
  return match ? decodeURIComponent(match[1]) : "";
}

async function parseError(response: Response): Promise<string> {
  try {
    const body = (await response.json()) as { error?: { message?: string } };
    return body.error?.message ?? `Request failed (${response.status})`;
  } catch {
    return `Request failed (${response.status})`;
  }
}

function currentCSRFToken() {
  return readCSRFCookie() || csrfToken;
}

async function refreshCSRFToken() {
  const response = await fetch("/api/v1/auth/csrf", { credentials: "include" });
  if (!response.ok) {
    throw new Error(await parseError(response));
  }
  const body = (await response.json()) as { csrf_token: string };
  setCSRFToken(body.csrf_token);
}

async function send<T>(path: string, init: RequestInit, retryCSRF: boolean): Promise<T> {
  const headers = new Headers(init.headers);
  const method = (init.method ?? "GET").toUpperCase();
  if (method !== "GET" && method !== "HEAD") {
    headers.set("X-CSRF-Token", currentCSRFToken());
  }
  if (init.body && !(init.body instanceof FormData) && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  const response = await fetch(path, {
    ...init,
    headers,
    credentials: "include",
  });
  if (!response.ok) {
    const message = await parseError(response);
    if (retryCSRF && response.status === 403 && message.toLowerCase().includes("csrf")) {
      await refreshCSRFToken();
      return send<T>(path, init, false);
    }
    throw new Error(message);
  }
  if (response.status === 204) {
    return undefined as T;
  }
  return (await response.json()) as T;
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  return send<T>(path, init, true);
}

export async function login(email: string, password: string): Promise<User> {
  const body = await api<{ user: User; csrf_token: string }>("/api/v1/auth/login", {
    method: "POST",
    body: JSON.stringify({ email, password }),
  });
  setCSRFToken(body.csrf_token);
  return body.user;
}

export async function restoreSession(): Promise<User | null> {
  const me = await fetch("/api/v1/auth/me", { credentials: "include" });
  if (me.status === 401) {
    return null;
  }
  if (!me.ok) {
    throw new Error(await parseError(me));
  }
  const user = (await me.json()) as User;
  const cookieToken = readCSRFCookie();
  if (cookieToken) {
    csrfToken = cookieToken;
    return user;
  }
  await refreshCSRFToken();
  return user;
}

export async function logout(): Promise<void> {
  await api<void>("/api/v1/auth/logout", { method: "POST" });
  setCSRFToken("");
}

async function postChat(collectionID: string, question: string, conversationID: string, retryCSRF: boolean): Promise<Response> {
  const response = await fetch(`/api/v1/collections/${collectionID}/chat`, {
    method: "POST",
    credentials: "include",
    headers: {
      "Content-Type": "application/json",
      "X-CSRF-Token": currentCSRFToken(),
    },
    body: JSON.stringify({
      question,
      conversation_id: conversationID,
    }),
  });
  if (retryCSRF && response.status === 403) {
    const message = await parseError(response);
    if (message.toLowerCase().includes("csrf")) {
      await refreshCSRFToken();
      return postChat(collectionID, question, conversationID, false);
    }
    throw new Error(message);
  }
  return response;
}

export async function streamChat(
  collectionID: string,
  question: string,
  conversationID: string,
  onEvent: (event: string, data: string) => void,
): Promise<void> {
  const response = await postChat(collectionID, question, conversationID, true);
  if (!response.ok || !response.body) {
    throw new Error(await parseError(response));
  }
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  while (true) {
    const { value, done } = await reader.read();
    if (done) {
      break;
    }
    buffer += decoder.decode(value, { stream: true });
    const parts = buffer.split("\n\n");
    buffer = parts.pop() ?? "";
    for (const part of parts) {
      const event = part.match(/^event: (.+)$/m)?.[1] ?? "message";
      const data = part.match(/^data: (.+)$/m)?.[1] ?? "";
      onEvent(event, data);
    }
  }
}
