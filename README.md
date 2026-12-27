# Runwell

Runwell answers operational questions from a team's own runbooks and cites the source files behind each answer.
It is for support and on-call engineers who need authorized, collection-scoped knowledge during an incident.

![Cited Markdown answer with compact citation chips](assets/workspace.png)

## Architecture

The browser talks to one origin. Traefik sends `/` to the React app and `/api` to the Go API. The API owns auth, authorization, retrieval, and chat. A worker extracts text, chunks documents, and writes embeddings. PostgreSQL with pgvector stores users, grants, immutable document versions, conversations, and HNSW vectors.

```mermaid
flowchart TB
  Browser[Browser]
  Ingress[Traefik]
  FE[Nginx and React]
  API[Go API]
  Worker[Go ingest worker]
  PG[(PostgreSQL and pgvector)]
  Files[Upload volume]
  Ollama[Ollama on the host]
  OpenAI[OpenAI API]

  Browser --> Ingress
  Ingress -->|"/"| FE
  Ingress -->|"/api"| API
  API --> PG
  API --> Files
  Worker --> PG
  Worker --> Files
  API --> Ollama
  Worker --> Ollama
  API -.-> OpenAI
  Worker -.-> OpenAI
```

Local development uses a user-managed Ollama service. Production is intended to use OpenAI. Tests and CI use mock chat, embedding, and vision providers.

## Quick start

You need Docker, k3d, kubectl, and Ollama already running on the host with `gemma3:latest` and `nomic-embed-text`. This project never installs, starts, stops, or reconfigures Ollama.

1. Create the local cluster and deploy Runwell:

```bash
make cluster-up
```

2. Open `http://runwell.localhost`.

3. Sign in as `admin@runwell.local` with password `runwell-dev`, upload a runbook into a collection, wait for ingest, and ask a question.

Local bootstrap also creates `editor@runwell.local` and `viewer@runwell.local` with the same password. Viewers can read granted collections. Editors can write only with a collection editor grant. Admins bypass collection grants, and those bypasses are audited.

## Design decisions

**pgvector over a dedicated vector database.** Runwell already needs PostgreSQL for users, sessions, collection grants, immutable document versions, conversations, citations, and audit events. Keeping embeddings in the same database lets retrieval filter by authorized `collection_id` and `current_ready_version_id` in one SQL query, and it keeps local and production operations to one stateful service. HNSW with cosine distance is enough for a team's runbook corpus. A separate vector store would add another system to deploy, secure, and keep consistent with collection permissions.

**Chunking.** The worker extracts text from `.txt`, `.md`, `.csv`, `.log`, and `.json` files as-is. PNG and JPEG uploads go through the vision provider, which returns a description that is then indexed. Extracted text is trimmed and split into contiguous windows of 500 Unicode runes with no overlap. That keeps ingest simple. A fact that sits on a window boundary can land in two chunks, and retrieval returns the top 5 hits from the latest successfully ingested version of each document in the selected collection.

**One embedding space at a time.** An embedding identity is `provider + model + dimensions + preprocess_version`. Each identity lives in its own physical `vector(n)` table, so mock 32-d vectors, Ollama 768-d vectors, and OpenAI 1536-d vectors stay in separate tables. Postgres allows only one `active` index. Retrieval loads that index and runs the query only when the current provider identity matches it. After a model or provider change, an admin reindexes into a new table and activates it; the previous index stays available for rollback.

## Layout

- `backend/` — Go module `github.com/dani-vaibhav/runwell`
- `frontend/` — React, TypeScript, Tailwind CSS, Vite, and React Router
- `deploy/` — k3d, Kubernetes, Helm, and Argo CD manifests
- `.env.development.example` — host-run local development
- `.env.kubernetes.example` — in-cluster defaults
- `.env.production.example` — OpenAI production configuration

## Build

Backend:

```bash
cd backend
go test ./...
go build -o bin/runwell-api ./cmd/api
go build -o bin/runwell-worker ./cmd/worker
go build -o bin/runwell-migrate ./cmd/migrate
```

Frontend:

```bash
cd frontend
npm install
npm run build
```

Host-run development requires PostgreSQL with pgvector. Copy `.env.development.example` to `.env`, start Postgres, apply migrations, then run the API, worker, and Vite UI:

```bash
cd backend
set -a && source ../.env && set +a
go run ./cmd/migrate
go run ./cmd/api
go run ./cmd/worker
```

```bash
cd frontend
npm install
npm run dev
```

The Vite dev server proxies `/api` to `http://localhost:8080`. Cookie `Secure` stays off for local HTTP. Production requires HTTPS and `COOKIE_SECURE=true`. Mutating requests still need a matching `Origin` and, after login, `X-CSRF-Token`.

Do not commit `.env` files or API keys.

## Providers

RAG code talks only to chat, embedding, and vision ports.

- Tests and CI use `AI_PROVIDER=mock`
- Host-run Go uses `AI_PROVIDER=ollama` and `http://localhost:11434`
- The local k3d cluster uses `AI_PROVIDER=ollama` and `http://host.k3d.internal:11434`
- Production uses `AI_PROVIDER=openai`

Default retrieval searches only the latest successfully ingested version of each document.

## Local Kubernetes

The k3d cluster named `runwell` has one control-plane node and three workers. Traefik serves `http://runwell.localhost`. The React app is same-origin with `/api`. PostgreSQL with pgvector stores auth data, immutable document versions, conversations, and HNSW embeddings.

```bash
make cluster-up
make cluster-api
make cluster-verify
```

`make cluster-up` creates the cluster and applies the Kustomize manifests. `make cluster-api` rebuilds images and rolls the workloads. After the local images exist, `make cluster-helm` adopts the namespace into the Helm release. The API exposes cluster-internal metrics at `/metrics`.

```bash
curl -sS http://runwell.localhost/api/v1/healthz
curl -sS -c /tmp/runwell.cookies -H 'Origin: http://runwell.localhost' -H 'Content-Type: application/json' \
  -d '{"email":"viewer@runwell.local","password":"runwell-dev"}' \
  http://runwell.localhost/api/v1/auth/login
```
