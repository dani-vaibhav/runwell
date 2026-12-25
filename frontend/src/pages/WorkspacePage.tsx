import { useEffect, useMemo, useState, type DragEvent, type FormEvent } from "react";
import { useSearchParams } from "react-router-dom";
import {
  api,
  logout,
  streamChat,
  type Citation,
  type Collection,
  type Conversation,
  type DocumentSummary,
  type DocumentVersion,
  type EvalReport,
  type IndexInfo,
  type Message,
  type User,
} from "../api";
import { CitationList } from "../citations";
import { MarkdownMessage } from "../markdown";
import { CollectionsNav } from "./CollectionsNav";

const collectionStorageKey = "runwell.collectionID";

type Props = {
  user: User;
  onLogout: () => void;
};

export function WorkspacePage({ user, onLogout }: Props) {
  const [searchParams, setSearchParams] = useSearchParams();
  const [collections, setCollections] = useState<Collection[]>([]);
  const [collectionID, setCollectionID] = useState("");
  const [documents, setDocuments] = useState<DocumentSummary[]>([]);
  const [documentsByCollection, setDocumentsByCollection] = useState<Record<string, DocumentSummary[]>>({});
  const [pendingDocument, setPendingDocument] = useState<DocumentSummary | null>(null);
  const [selectedDocument, setSelectedDocument] = useState<DocumentSummary | null>(null);
  const [versions, setVersions] = useState<DocumentVersion[]>([]);
  const [conversations, setConversations] = useState<Conversation[]>([]);
  const [conversationID, setConversationID] = useState("");
  const [messages, setMessages] = useState<Message[]>([]);
  const [question, setQuestion] = useState("");
  const [citations, setCitations] = useState<Citation[]>([]);
  const [indexes, setIndexes] = useState<IndexInfo[]>([]);
  const [evalReport, setEvalReport] = useState<EvalReport | null>(null);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const [uploading, setUploading] = useState(false);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [profileOpen, setProfileOpen] = useState(false);
  const allowedUpload = ".txt,.md,.markdown,.csv,.log,.json,.png,.jpg,.jpeg";
  const canWrite = user.global_role === "editor" || user.global_role === "admin";
  const canManageCollections = canWrite;
  const isAdmin = user.global_role === "admin";
  const profileInitials = user.email.slice(0, 1).toUpperCase();

  const activeCollection = useMemo(
    () => collections.find((collection) => collection.id === collectionID) ?? null,
    [collections, collectionID],
  );

  useEffect(() => {
    void loadCollections();
  }, []);

  useEffect(() => {
    if (!collectionID) {
      return;
    }
    void loadCollectionState(collectionID);
  }, [collectionID]);

  useEffect(() => {
    if (!profileOpen) {
      return;
    }
    function closeOnEscape(event: KeyboardEvent) {
      if (event.key === "Escape") {
        setProfileOpen(false);
      }
    }
    window.addEventListener("keydown", closeOnEscape);
    return () => window.removeEventListener("keydown", closeOnEscape);
  }, [profileOpen]);

  function rememberCollection(id: string) {
    setCollectionID(id);
    if (id) {
      sessionStorage.setItem(collectionStorageKey, id);
      setSearchParams({ collection: id }, { replace: true });
      return;
    }
    sessionStorage.removeItem(collectionStorageKey);
    setSearchParams({}, { replace: true });
  }

  async function loadCollections(preferredID = collectionID) {
    try {
      const body = await api<{ collections: Collection[] }>("/api/v1/collections");
      const nextCollections = [...(body.collections ?? [])].sort((a, b) => a.name.localeCompare(b.name));
      setCollections(nextCollections);
      const savedID = preferredID || searchParams.get("collection") || sessionStorage.getItem(collectionStorageKey) || "";
      const nextID = nextCollections.some((collection) => collection.id === savedID) ? savedID : (nextCollections[0]?.id ?? "");
      if (nextID !== collectionID) {
        rememberCollection(nextID);
      } else if (nextID) {
        sessionStorage.setItem(collectionStorageKey, nextID);
      }
      const docsEntries = await Promise.all(
        nextCollections.map(async (collection) => {
          const docs = await api<{ documents: DocumentSummary[] }>(`/api/v1/collections/${collection.id}/documents`);
          return [collection.id, docs.documents ?? []] as const;
        }),
      );
      setDocumentsByCollection(Object.fromEntries(docsEntries));
      if (isAdmin) {
        const indexBody = await api<{ indexes: IndexInfo[] }>("/api/v1/admin/indexes");
        setIndexes(indexBody.indexes ?? []);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to load collections");
    }
  }

  async function loadCollectionState(id: string) {
    try {
      const [docs, chats] = await Promise.all([
        api<{ documents: DocumentSummary[] }>(`/api/v1/collections/${id}/documents`),
        api<{ conversations: Conversation[] }>(`/api/v1/collections/${id}/conversations`),
      ]);
      const nextDocuments = docs.documents ?? [];
      setDocuments(nextDocuments);
      setDocumentsByCollection((current) => ({ ...current, [id]: nextDocuments }));
      setCollections((current) =>
        current.map((collection) => (collection.id === id ? { ...collection, document_count: nextDocuments.length } : collection)),
      );
      setConversations(chats.conversations ?? []);
      setSelectedDocument(null);
      setVersions([]);
      setConversationID("");
      setMessages([]);
      setCitations([]);
      if (pendingDocument && pendingDocument.collection_id === id) {
        await openDocument(pendingDocument);
        setPendingDocument(null);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to load collection");
    }
  }

  async function handleCreateCollection(name: string) {
    const created = await api<Collection>("/api/v1/collections", {
      method: "POST",
      body: JSON.stringify({ name }),
    });
    await loadCollections(created.id);
    rememberCollection(created.id);
  }

  async function handleRenameCollection(id: string, name: string) {
    await api<Collection>(`/api/v1/collections/${id}`, {
      method: "PATCH",
      body: JSON.stringify({ name }),
    });
    await loadCollections(collectionID);
  }

  async function handleDeleteCollection(id: string) {
    await api<void>(`/api/v1/collections/${id}`, { method: "DELETE" });
    const remaining = collections.filter((collection) => collection.id !== id);
    const nextID = collectionID === id ? (remaining[0]?.id ?? "") : collectionID;
    await loadCollections(nextID);
    rememberCollection(nextID);
    if (!nextID) {
      setDocuments([]);
      setConversations([]);
    }
  }

  async function openDocument(document: DocumentSummary) {
    const body = await api<{ document: DocumentSummary; versions: DocumentVersion[] }>(`/api/v1/documents/${document.id}`);
    setSelectedDocument(body.document);
    setVersions(body.versions ?? []);
  }

  function chooseFile(file: File | null, input?: HTMLInputElement | null) {
    if (!file) {
      setSelectedFile(null);
      return;
    }
    const dot = file.name.lastIndexOf(".");
    const extension = dot >= 0 ? file.name.slice(dot).toLowerCase() : "";
    if (!allowedUpload.split(",").includes(extension)) {
      setSelectedFile(null);
      if (input) {
        input.value = "";
      }
      setError("Use a .txt, .md, .csv, .log, .json, .png, or .jpg runbook.");
      return;
    }
    setError("");
    setSelectedFile(file);
  }

  async function uploadFile(file: File) {
    if (!collectionID) {
      setError("Select a collection before uploading.");
      return false;
    }
    setUploading(true);
    setStatus("Uploading…");
    setError("");
    try {
      const payload = new FormData();
      payload.append("file", file);
      const queued = await api<{ job_id?: string; reused: boolean; status: string }>(
        `/api/v1/collections/${collectionID}/documents`,
        { method: "POST", body: payload },
      );
      if (queued.reused) {
        setStatus("Checksum matched an existing version.");
      } else if (queued.job_id) {
        await waitForJob(queued.job_id);
        setStatus("Ingest completed.");
      } else {
        setStatus("Upload accepted.");
      }
      setSelectedFile(null);
      await loadCollectionState(collectionID);
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : "Upload failed");
      setStatus("");
      return false;
    } finally {
      setUploading(false);
    }
  }

  async function handleUpload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    if (!selectedFile) {
      setError((current) => current || "Choose a file before uploading.");
      return;
    }
    if (await uploadFile(selectedFile)) {
      form.reset();
    }
  }

  function handleDrop(event: DragEvent<HTMLFormElement>) {
    event.preventDefault();
    const file = event.dataTransfer.files[0] ?? null;
    chooseFile(file);
  }

  async function waitForJob(jobID: string) {
    for (let attempt = 0; attempt < 40; attempt += 1) {
      const job = await api<{ status: string; last_error?: string }>(`/api/v1/ingest-jobs/${jobID}`);
      if (job.status === "succeeded") {
        return;
      }
      if (job.status === "failed") {
        throw new Error(job.last_error || "Ingest failed");
      }
      await new Promise((resolve) => setTimeout(resolve, 400));
    }
    throw new Error("Ingest is still running");
  }

  async function handleDelete(document: DocumentSummary) {
    if (!collectionID) {
      return;
    }
    setError("");
    try {
      await api<void>(`/api/v1/collections/${collectionID}/documents/${document.id}`, { method: "DELETE" });
      await loadCollectionState(collectionID);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Delete failed");
    }
  }

  async function openConversation(conversation: Conversation) {
    const body = await api<{ messages: Message[] }>(`/api/v1/conversations/${conversation.id}/messages`);
    setConversationID(conversation.id);
    setMessages(body.messages ?? []);
    const last = [...body.messages].reverse().find((message) => message.role === "assistant");
    setCitations(last?.citations ?? []);
  }

  async function handleAsk(event: FormEvent) {
    event.preventDefault();
    if (!collectionID || !question.trim()) {
      return;
    }
    setError("");
    const nextCitations: Citation[] = [];
    let answer = "";
    try {
      await streamChat(collectionID, question.trim(), conversationID, (eventName, data) => {
        if (eventName === "citation") {
          nextCitations.push(JSON.parse(data) as Citation);
          setCitations([...nextCitations]);
        }
        if (eventName === "token") {
          const payload = JSON.parse(data) as { text: string };
          answer = payload.text;
        }
        if (eventName === "done") {
          const payload = JSON.parse(data) as { conversation_id: string };
          setConversationID(payload.conversation_id);
        }
        if (eventName === "error") {
          throw new Error("Chat failed");
        }
      });
      setMessages((current) => [
        ...current,
        { id: "local-user", conversation_id: conversationID, role: "user", content: question.trim() },
        { id: "local-assistant", conversation_id: conversationID, role: "assistant", content: answer, citations: nextCitations },
      ]);
      setQuestion("");
      const chats = await api<{ conversations: Conversation[] }>(`/api/v1/collections/${collectionID}/conversations`);
      setConversations(chats.conversations ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Chat failed");
    }
  }

  async function handleReindex() {
    setError("");
    setStatus("Reindexing…");
    try {
      await api("/api/v1/admin/indexes/reindex", { method: "POST", body: "{}" });
      const indexBody = await api<{ indexes: IndexInfo[] }>("/api/v1/admin/indexes");
      setIndexes(indexBody.indexes ?? []);
      setStatus("New embedding index is active.");
    } catch (err) {
      setStatus("");
      setError(err instanceof Error ? err.message : "Reindex failed");
    }
  }

  async function handleRollback() {
    setError("");
    try {
      await api("/api/v1/admin/indexes/rollback", { method: "POST", body: "{}" });
      const indexBody = await api<{ indexes: IndexInfo[] }>("/api/v1/admin/indexes");
      setIndexes(indexBody.indexes ?? []);
      setStatus("Rolled back to the previous index.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Rollback failed");
    }
  }

  async function handleEval() {
    setError("");
    try {
      const report = await api<EvalReport>("/api/v1/admin/eval", { method: "POST", body: "{}" });
      setEvalReport(report);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Evaluation failed");
    }
  }

  async function handleLogout() {
    await logout();
    onLogout();
  }

  return (
    <div className="min-h-screen bg-slate-50 text-slate-900">
      <header className="border-b border-slate-200 bg-white">
        <div className="mx-auto flex max-w-7xl items-center justify-between px-6 py-4">
          <div>
            <p className="text-xs font-medium uppercase tracking-wide text-teal-700">Runwell</p>
            <h1 className="text-xl font-semibold">Operations knowledge assistant</h1>
          </div>
          <div className="flex items-center gap-4 text-sm text-slate-600">
            <div className="relative">
              <button
                type="button"
                className="flex h-10 w-10 items-center justify-center rounded-full bg-teal-700 text-sm font-semibold text-white"
                aria-label={`Profile for ${user.email}`}
                aria-expanded={profileOpen}
                onClick={() => setProfileOpen((open) => !open)}
              >
                {profileInitials}
              </button>
              {profileOpen ? (
                <div className="absolute right-0 top-12 z-10 w-64 rounded-xl border border-slate-200 bg-white p-3 shadow-lg">
                  <p className="text-sm font-medium text-slate-800">{user.email}</p>
                  <p className="mt-1 text-xs uppercase tracking-wide text-slate-500">{user.global_role}</p>
                </div>
              ) : null}
            </div>
            <button className="rounded-lg border border-slate-300 px-3 py-1.5" onClick={() => void handleLogout()}>
              Sign out
            </button>
          </div>
        </div>
      </header>

      {error ? <p className="mx-auto max-w-7xl px-6 pt-4 text-sm text-rose-700">{error}</p> : null}

      <main className="mx-auto grid max-w-7xl gap-6 px-4 py-6 sm:px-6 lg:grid-cols-[260px_1fr_1fr]">
        <CollectionsNav
          collections={collections}
          selectedID={collectionID}
          documentsByCollection={documentsByCollection}
          canManage={canManageCollections}
          onSelect={(id) => {
            setError("");
            rememberCollection(id);
          }}
          onOpenDocument={(id, document) => {
            setError("");
            if (id !== collectionID) {
              setPendingDocument(document);
              rememberCollection(id);
              return;
            }
            void openDocument(document);
          }}
          onCreate={handleCreateCollection}
          onRename={handleRenameCollection}
          onDelete={handleDeleteCollection}
        />

        <section className="rounded-2xl border border-slate-200 bg-white p-4">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold text-slate-700">{activeCollection?.name ?? "Documents"}</h2>
            {status ? <p className="text-xs text-teal-700">{status}</p> : null}
          </div>
          {canWrite ? (
            <form
              className="mt-4 space-y-2"
              onSubmit={(event) => void handleUpload(event)}
              onDragOver={(event) => event.preventDefault()}
              onDrop={handleDrop}
            >
              <div className="flex flex-wrap items-center gap-2">
                <label className="cursor-pointer rounded-lg border border-slate-300 px-3 py-1.5 text-sm text-slate-700">
                  Choose file
                  <input
                    className="sr-only"
                    type="file"
                    name="file"
                    aria-label="Runbook file"
                    accept={allowedUpload}
                    onChange={(event) => chooseFile(event.target.files?.[0] ?? null, event.target)}
                  />
                </label>
                <button
                  className="rounded-lg bg-teal-700 px-3 py-1.5 text-sm text-white disabled:opacity-60"
                  type="submit"
                  disabled={uploading || !collectionID}
                >
                  {uploading ? "Uploading…" : "Upload"}
                </button>
              </div>
              <p className="text-xs text-slate-500">
                {selectedFile ? selectedFile.name : "Drop a runbook here, or choose a .txt, .md, .csv, .log, .json, .png, or .jpg file."}
              </p>
            </form>
          ) : (
            <p className="mt-4 text-sm text-slate-500">Viewers can read granted collections and cannot upload.</p>
          )}
          {!collectionID ? (
            <p className="mt-4 text-sm text-slate-500">Select a collection to view its documents.</p>
          ) : documents.length === 0 ? (
            <p className="mt-4 text-sm text-slate-500">This collection has no documents yet.</p>
          ) : (
            <ul className="mt-4 divide-y divide-slate-100">
              {documents.map((document) => (
                <li key={document.id} className="flex items-center justify-between py-3">
                  <button className="text-left text-sm font-medium text-slate-800" onClick={() => void openDocument(document)}>
                    {document.filename}
                  </button>
                  {canWrite ? (
                    <button className="text-xs text-rose-700" onClick={() => void handleDelete(document)}>
                      Delete
                    </button>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
          {selectedDocument ? (
            <div className="mt-4 rounded-xl bg-slate-50 p-3">
              <h3 className="text-sm font-semibold">Version history</h3>
              <ul className="mt-2 space-y-1 text-xs text-slate-600">
                {versions.map((version) => (
                  <li key={version.id}>
                    v{version.version_number} · {version.status} · {version.checksum_sha256.slice(0, 12)}
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </section>

        <section className="rounded-2xl border border-slate-200 bg-white p-4">
          <h2 className="text-sm font-semibold text-slate-700">Cited answers</h2>
          <div className="mt-3 flex flex-wrap gap-2">
            {conversations.map((conversation) => (
              <button
                key={conversation.id}
                className="rounded-full bg-slate-100 px-3 py-1 text-xs text-slate-700"
                onClick={() => void openConversation(conversation)}
              >
                {conversation.title}
              </button>
            ))}
          </div>
          <div className="mt-4 max-h-[28rem] space-y-3 overflow-y-auto">
            {messages.map((message) => (
              <article key={message.id} className="rounded-xl bg-slate-50 p-3 text-sm">
                <p className="text-xs font-medium uppercase tracking-wide text-slate-500">{message.role}</p>
                {message.role === "assistant" ? (
                  <MarkdownMessage text={message.content} />
                ) : (
                  <p className="mt-1 whitespace-pre-wrap">{message.content}</p>
                )}
              </article>
            ))}
          </div>
          <CitationList citations={citations} />
          <form className="mt-4 space-y-2" onSubmit={(event) => void handleAsk(event)}>
            <textarea
              className="h-24 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
              value={question}
              onChange={(event) => setQuestion(event.target.value)}
              placeholder="Ask about a granted runbook"
            />
            <button className="rounded-lg bg-teal-700 px-3 py-1.5 text-sm text-white" type="submit">
              Ask
            </button>
          </form>
        </section>
      </main>

      {isAdmin ? (
        <section className="mx-auto mb-8 max-w-7xl rounded-2xl border border-slate-200 bg-white p-4">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="text-sm font-semibold text-slate-700">Embedding indexes</h2>
            <button className="rounded-lg border border-slate-300 px-3 py-1.5 text-sm" onClick={() => void handleReindex()}>
              Reindex
            </button>
            <button className="rounded-lg border border-slate-300 px-3 py-1.5 text-sm" onClick={() => void handleRollback()}>
              Rollback
            </button>
            <button className="rounded-lg border border-slate-300 px-3 py-1.5 text-sm" onClick={() => void handleEval()}>
              Run mock eval
            </button>
          </div>
          <ul className="mt-3 space-y-1 text-xs text-slate-600">
            {indexes.map((index) => (
              <li key={index.id}>
                {index.status} · {index.provider}/{index.model} · {index.dimensions}d · {index.preprocess_version}
              </li>
            ))}
          </ul>
          {evalReport ? (
            <p className="mt-3 text-xs text-slate-600">
              recall {evalReport.recall.toFixed(2)} · citation {evalReport.citation_correctness.toFixed(2)} · relevance{" "}
              {evalReport.relevance.toFixed(2)} · hallucination {evalReport.hallucination_rate.toFixed(2)}
            </p>
          ) : null}
        </section>
      ) : null}

    </div>
  );
}
