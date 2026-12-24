# Runwell

Runwell is an operations knowledge assistant for support and on-call engineering teams. It is being built as a Go API, a React frontend, and PostgreSQL with pgvector.

This repository currently contains the M7 React workspace, M8 asynchronous ingest, M9 cited conversations, M10 embedding migration plus mock evaluation, M11 hardening, and M12 Helm plus GitOps packaging, on top of the M1–M6 foundation.

## Layout

- `backend/` — Go module `github.com/dani-vaibhav/runwell`
- `frontend/` — React, TypeScript, Tailwind CSS, Vite, and React Router
- `docs/architecture.md` — approved Phase 2 architecture
- `.env.development.example` — host-run local development
- `.env.kubernetes.example` — in-cluster defaults using mock AI providers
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

Host-run development requires PostgreSQL. Copy `.env.development.example` to `.env`, start Postgres, apply migrations, then run the API:

```bash
cd backend
set -a && source ../.env && set +a
go run ./cmd/migrate
go run ./cmd/api
go run ./cmd/worker
curl -sS http://127.0.0.1:8080/healthz
curl -sS http://127.0.0.1:8080/api/v1/readyz
```

Local bootstrap accounts, when `AUTH_BOOTSTRAP=true`:

- `admin@runwell.local`
- `editor@runwell.local`
- `viewer@runwell.local`

The password is `AUTH_BOOTSTRAP_PASSWORD`. Viewers can read granted collections and cannot upload. Editors can write only when they also have a collection editor grant. Admins bypass collection grants, and those bypasses are audited.

Cookie `Secure` stays off for local HTTP. Production requires HTTPS and `COOKIE_SECURE=true`. Mutating requests still need a matching `Origin` and, after login, `X-CSRF-Token`.

Do not commit `.env` files or API keys.

## Providers

RAG code talks only to chat, embedding, and vision ports.

- Kubernetes defaults to `AI_PROVIDER=mock`
- Host-run Go uses `AI_PROVIDER=ollama` and `http://localhost:11434` when you already have Ollama running
- Production uses `AI_PROVIDER=openai`

Embedding identity is `provider + model + dimensions + preprocess_version`. Incompatible spaces are never mixed. Default retrieval searches only the latest successfully ingested version of each document.

## Local AI

Host-run development expects a user-managed Ollama service at `http://localhost:11434`. Kubernetes defaults to mock providers. Production uses OpenAI. This project never installs, starts, stops, or reconfigures Ollama.

## Local Kubernetes

The k3d cluster named `runwell` has one control-plane node and three workers. Traefik serves `http://runwell.localhost`. The React app is same-origin with `/api`. PostgreSQL with pgvector stores auth data, immutable document versions, conversations, and HNSW embeddings.

```bash
make cluster-up
make cluster-api
make cluster-verify
```

The cluster does not require Ollama. In-cluster configuration uses `AI_PROVIDER=mock`.

M11 hardening is documented in `docs/hardening.md`. The API exposes cluster-internal metrics at `/metrics`. Helm, CI/CD, and Argo CD are documented in `docs/deploy.md`. After the local images exist, `make cluster-helm` adopts the k3d namespace into the Helm release.

```bash
curl -sS http://runwell.localhost/api/v1/healthz
curl -sS -c /tmp/runwell.cookies -H 'Origin: http://runwell.localhost' -H 'Content-Type: application/json' \
  -d '{"email":"viewer@runwell.local","password":"runwell-dev"}' \
  http://runwell.localhost/api/v1/auth/login
```
