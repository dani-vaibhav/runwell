# Runwell — Refined Phase 2 Architecture

Status: architecture approved. M11 hardening and M12 Helm plus GitOps packaging are complete and waiting for review.  
Product: Runwell, an operations knowledge assistant for support and on-call engineering teams.  
Go module: `github.com/dani-vaibhav/runwell`.  
Git identity, owned exclusively by the user: `dani-vaibhav` / `danivaibhav@zohomail.in`.

This document supersedes the previous Phase 2 chat proposal. Approved product direction is unchanged: Go/Chi backend, React/TypeScript/Tailwind/Vite frontend, PostgreSQL/pgvector, REST + SSE, server-managed sessions, Ollama for local host development, OpenAI for production, Docker, k3d, GitHub Actions, later Helm and Argo CD.

---

## Resolved decisions

1. **Ingress:** Traefik. `/` → React/Nginx. `/api` → Go backend. Same-origin communication.
2. **Ollama:** Manually managed on macOS. Host-run Go uses `http://localhost:11434`. Kubernetes defaults to mock providers. Cluster-to-Ollama is optional and must not require changing Ollama configuration. Production uses OpenAI.
3. **Local browser access:** `http://runwell.localhost`. HTTP is acceptable locally. Secure cookies are disabled only for local HTTP. Production uses HTTPS and Secure cookies. CSRF and origin validation remain required.
4. **Documents:** Checksum deduplication and immutable versions. Same collection + same SHA-256 reuses the existing version. Same collection + same filename + different checksum creates a new version. Same content in another collection is a separate collection-scoped document. Historical versions are never overwritten. Only successfully ingested versions are retrievable. Default retrieval uses the latest successfully ingested version.
5. **Go module path:** `github.com/dani-vaibhav/runwell` for `go.mod` and all Go imports.
6. **Course archive:** Preserve `rag-course/` unchanged. Build Runwell in a separate clean directory. Do not publish course assets, branding, or copied course code. Archive `rag-course/` outside the public repository only after Runwell is complete and verified.
7. **Authorization:** Global roles Viewer, Editor, Admin plus per-user collection permissions. Collection Viewer is read. Collection Editor is read/write. Admin is global administrative access. Enforce in Go. Authorize collections before vector retrieval. Protect downloads, uploads, edits, and deletion. Audit permission changes and admin bypass.

### Git and GitHub ownership

The user performs every Git and GitHub operation. Implementation work may inspect repository status. It must not run `git init`, `git add`, `git commit`, `git push`, `git pull`, branch changes, remote changes, history rewrites, or Git configuration changes. After each milestone, a suggested commit message is provided and work stops for approval.

---

## Runtime placement

| Component | Where it runs | Local development | Production intent |
|---|---|---|---|
| Ollama | macOS, outside Kubernetes | User-managed; host Go uses `localhost:11434` | Not used |
| Mock AI providers | Go process | Default inside Kubernetes | Not used |
| OpenAI API | External SaaS | Unused by default tests | Chat, embeddings, vision |
| Browser | macOS | `http://runwell.localhost` | HTTPS origin |
| Docker Engine | macOS | Hosts k3d nodes and image builds | CI image builds |
| k3d 1 server + 3 agents | Docker containers | Local cluster | Replaced by real nodes |
| Traefik | Kubernetes | Path routing `/` and `/api` | Cluster ingress + TLS later |
| React/Nginx | Kubernetes frontend pool | Stateless | Stateless |
| Go API + workers | Kubernetes backend pool | Mock providers by default | OpenAI providers |
| PostgreSQL + pgvector | Kubernetes data pool | StatefulSet + PVC | Managed Postgres or HA |
| `rag-course/` | Workspace archive | Untouched local archive | Never published |
| Runwell source | Separate `runwell/` directory | Created in M1 | Public repository contents |

---

## 1. Refined system architecture

The browser talks only to Traefik on one origin. Traefik sends `/` to Nginx and `/api` to the Go API. The API owns authentication, authorization, RAG, ingest, provider calls, and the database. React never receives database credentials, session secrets, or AI keys.

```mermaid
flowchart TB
  Browser[Browser]
  Ingress[Traefik Ingress]
  FE[Nginx React frontend]
  API[Go API]
  Worker[Go ingest and reindex workers]
  PG[(PostgreSQL plus pgvector)]
  Files[Upload PVC]
  Mock[Mock providers]
  Ollama[Ollama on macOS]
  OpenAI[OpenAI API]

  Browser -->|http://runwell.localhost| Ingress
  Ingress -->|/| FE
  Ingress -->|/api| API
  API --> PG
  API --> Files
  Worker --> PG
  Worker --> Files
  API --> Mock
  Worker --> Mock
  API -.->|optional local host or optional cluster| Ollama
  Worker -.->|optional| Ollama
  API -->|production| OpenAI
  Worker -->|production| OpenAI
```

**Process split**
- `runwell-api`: REST, SSE, auth, retrieval, chat
- `runwell-worker`: ingest and re-embedding jobs
- `runwell-migrate`: schema Job

**Provider modes**
- Host-run local Go: `AI_PROVIDER=ollama`, `OLLAMA_BASE_URL=http://localhost:11434`
- Kubernetes local default: `AI_PROVIDER=mock`
- Optional Kubernetes Ollama: only if the user-managed macOS service is already reachable from pods without configuration changes
- Production: `AI_PROVIDER=openai`

**Replica policy**
- Frontend: 2 replicas, stateless
- API: multi-replica capable; local file PVC may keep API at 1 replica until object storage
- Worker: 1 replica locally
- Postgres: 1 StatefulSet replica locally

---

## 2. Component responsibility matrix

| Component | Responsibility | Milestone |
|---|---|---|
| `rag-course/` archive | Preserved local course tree; never imported into Runwell | All |
| `runwell/` source tree | Clean application repository layout | M1 |
| Go module `github.com/dani-vaibhav/runwell` | Backend imports and builds | M1 |
| k3d | Local 1 control-plane + 3 worker cluster | M2 |
| Traefik Ingress | Same-origin `/` and `/api` routing on `runwell.localhost` | M2 |
| Services | ClusterIP for frontend, api, postgres | M2 / M6 / M7 |
| Deployments | Frontend, API, worker | M3 / M7 / M8 |
| StatefulSet | PostgreSQL | M6 |
| Jobs | Migrations | M6 |
| ConfigMaps | Non-secret config, including provider mode | M2 / M5 |
| Secrets | DB credentials, session secret, OpenAI key | M2 / M4 / M5 |
| PV / PVC / local-path | Postgres data and uploads | M6 |
| NetworkPolicies | Default deny; frontend cannot reach Postgres | M2 / M11 |
| Probes and resources | Startup, readiness, liveness, requests/limits | M3 / M6 / M7 / M11 |
| Authn/authz | Sessions, CSRF, global roles, collection grants | M4 |
| Provider ports | Chat, embedding, vision; mock, Ollama, OpenAI adapters | M5 |
| Document versions | Immutable versions, checksum reuse, latest-ready retrieval | M6 / M8 |
| React SPA | Same-origin UI | M7 |
| Async ingest | `202`, jobs, retries, version activation | M8 |
| Conversations + citations | SSE grounded answers | M9 |
| Embedding migration + eval | Index lifecycle and RAG metrics | M10 |
| HPA, hardening, CI | Scale and security | M11 |
| Helm + Argo CD | Packaging and GitOps | M12 |

---

## 3. Database schema and ER diagram

Logical documents and immutable versions are separate. Ingest jobs attach to a version. Chunks and retrieval attach to a version. Collection access is a per-user grant.

```mermaid
erDiagram
  users ||--o{ sessions : has
  users ||--o{ collection_permissions : granted
  collections ||--o{ collection_permissions : scoped
  collections ||--o{ documents : contains
  documents ||--o{ document_versions : versions
  documents ||--o| document_versions : current_ready
  document_versions ||--o{ ingest_jobs : processed_by
  document_versions ||--o{ chunks : split_into
  embedding_indexes ||--o{ chunks : indexed_for
  chunks ||--o{ citations : cited_by
  users ||--o{ conversations : owns
  collections ||--o{ conversations : scopes
  conversations ||--o{ messages : contains
  messages ||--o{ citations : includes
  users ||--o{ audit_events : actor

  users {
    uuid id PK
    citext email UK
    text password_hash
    text global_role
  }
  sessions {
    uuid id PK
    uuid user_id FK
    bytea token_hash UK
    timestamptz expires_at
    timestamptz revoked_at
  }
  collections {
    uuid id PK
    text slug UK
    text name
  }
  collection_permissions {
    uuid collection_id FK
    uuid user_id FK
    text access
  }
  documents {
    uuid id PK
    uuid collection_id FK
    text filename
    uuid current_ready_version_id FK
  }
  document_versions {
    uuid id PK
    uuid document_id FK
    uuid collection_id FK
    int version_number
    text checksum_sha256
    text filename
    text content_type
    text storage_key
    text status
  }
  ingest_jobs {
    uuid id PK
    uuid document_version_id FK
    text status
    int attempts
    timestamptz available_at
  }
  embedding_indexes {
    uuid id PK
    text provider
    text model
    int dimensions
    text status
    text physical_table
  }
  chunks {
    uuid id PK
    uuid document_version_id FK
    uuid index_id FK
    int chunk_index
    text content
  }
  conversations {
    uuid id PK
    uuid user_id FK
    uuid collection_id FK
  }
  messages {
    uuid id PK
    uuid conversation_id FK
    text role
    text content
  }
  citations {
    uuid message_id FK
    uuid chunk_id FK
    real score
  }
```

### Constraints

- `users.email` unique
- `collections.slug` unique
- `collection_permissions (collection_id, user_id)` unique; `access` in (`viewer`, `editor`)
- `documents (collection_id, filename)` unique: filename identifies the logical document inside a collection
- `document_versions (document_id, version_number)` unique
- `document_versions (collection_id, checksum_sha256)` unique: same bytes in one collection reuse one version
- `chunks (document_version_id, index_id, chunk_index)` unique
- Partial unique index: one `embedding_indexes` row with `status = 'active'`
- `documents.current_ready_version_id` references a version of the same document
- Version rows are append-only; updates are limited to status and ingest metadata

### Deduplication and versioning rules

| Upload condition | Result |
|---|---|
| Same collection, same SHA-256 | Reuse existing `document_versions` row; return that version; create no new job if it is already `ready` |
| Same collection, same filename, different SHA-256 | Create `version_number + 1` on the existing logical document |
| Same SHA-256, different collection | Create a separate collection-scoped document and version |
| New filename and new checksum in the collection | Create a new logical document and version 1 |
| Historical version | Never overwritten or deleted by a later upload |

Retrieval eligibility:
- A version is retrievable only when `document_versions.status = 'ready'` and its chunks exist for the active embedding index
- Default retrieval uses `documents.current_ready_version_id`, which points at the latest successfully ingested version
- A failed newer version leaves the previous ready version active
- Historical ready versions remain stored for audit and explicit inspection, and stay out of default search

### Transaction boundaries

**Reuse path**
1. Compute SHA-256
2. `SELECT` existing version by `(collection_id, checksum)`
3. Return existing document/version; no write except audit if required

**New version path**
1. Insert or lock logical `documents` row by `(collection_id, filename)`
2. Insert immutable `document_versions` row with status `queued`
3. Insert `ingest_jobs` row for that exact `document_version_id`
4. Commit, then return `202`

**Successful ingest**
1. Insert chunks for the version
2. Insert vectors into the active physical embedding table
3. Set version status `ready`
4. Set `documents.current_ready_version_id` to this version if it is the latest ready version
5. Set job `succeeded`
6. Commit as one transaction

**Failed ingest**
1. Retry with backoff until max attempts
2. Mark job and version `failed`
3. Leave `current_ready_version_id` unchanged

### Other schema notes

- Embedding identity remains `provider + model + dimensions + preprocess_version`
- Incompatible spaces use separate physical vector tables
- Sessions store hashed tokens
- Audit events record permission changes, admin bypass, deletes, reindex, and rollback
- App role is DML-only; migrator role owns DDL
- Retrieval SQL always filters by authorized `collection_id` values and `current_ready_version_id`

---

## 4. Document ingestion workflow

```mermaid
sequenceDiagram
  participant UI as React
  participant API as Go API
  participant Authz as Authorization
  participant DB as Postgres
  participant W as Worker
  participant Emb as EmbeddingProvider

  UI->>API: POST /api/v1/collections/{id}/documents
  API->>Authz: require collection editor or admin
  API->>API: size, MIME, SHA-256
  API->>DB: lookup collection checksum
  alt checksum exists
    API-->>UI: 200 reused version
  else filename exists with new checksum
    API->>DB: insert version N+1 and job
    API-->>UI: 202 job_id
  else new document
    API->>DB: insert document, version 1, and job
    API-->>UI: 202 job_id
  end
  W->>DB: claim job FOR UPDATE SKIP LOCKED
  W->>Emb: chunk and embed
  W->>DB: activate version if ingest succeeds
```

**API contracts**
- `POST /api/v1/collections/{collectionID}/documents`  
  - `200` reused ready version  
  - `202` accepted new version with `job_id`, `document_id`, `version_id`  
  - `403` missing collection write access
- `GET /api/v1/documents/{documentID}` returns logical document plus version history
- `GET /api/v1/documents/{documentID}/versions/{versionID}` returns one immutable version
- `GET /api/v1/documents/{documentID}/versions/{versionID}/content` downloads that version after read authorization
- `GET /api/v1/ingest-jobs/{jobID}` returns job status for the exact version
- `DELETE /api/v1/documents/{documentID}` is a logical delete of the document from retrieval; historical version bytes remain until retention cleanup

**Worker rules**
- Bounded pool
- Job belongs to one `document_version_id`
- Storage key: `collections/{collection_id}/versions/{version_id}`
- MIME sniffing, extension allow-list, 10 MiB initial limit
- Exponential backoff, max 5 attempts
- Graceful shutdown: stop claiming, finish or release leases
- Duplicate in-flight upload of the same checksum waits on or returns the existing version

**Tests**
- Same checksum reuse
- New checksum creates a new version and preserves the old file
- Cross-collection same checksum creates a second document
- Failed v2 leaves v1 retrievable
- Successful v2 switches default retrieval to v2
- Viewer cannot upload or download outside granted collections

---

## 5. Security architecture and threat model

### Authentication
- Argon2id password hashes
- Server-managed sessions, hashed at rest
- Cookie `runwell_session`: `HttpOnly`, `SameSite=Lax`, `Path=/`
- Local `http://runwell.localhost`: `Secure=false`
- Production HTTPS: `Secure=true`
- Idle and absolute expiry, logout, revocation
- Login rate limiting and generic errors

### CSRF and origin validation
Cookie authentication requires CSRF on state-changing requests, including SSE `POST` chat:
- `GET /api/v1/auth/csrf` issues a session-bound token
- Client sends `X-CSRF-Token`
- Validate `Origin` / `Referer` against the configured public origin
- Local allowed origin: `http://runwell.localhost`
- Production allowed origin: the HTTPS site origin

### Authorization model

Global roles:
- **Viewer:** may receive collection read grants
- **Editor:** may receive collection read or write grants
- **Admin:** global administrative access

Collection permissions:
- **Viewer:** read collections, documents, versions, downloads, and chat in that collection
- **Editor:** Viewer rights plus upload, metadata edit, and delete in that collection
- **Admin:** all collections and administrative operations

Effective access for non-admin users is the combination of global role and collection grant:
- No collection grant means no access
- Collection write requires global Editor or Admin **and** collection `editor` grant
- Global Viewer remains read-only even if a collection editor grant is present
- Admin bypass is allowed and audited

Enforcement points in Go:
- Collection list/detail
- Document upload, metadata edit, delete, download
- Conversation create and chat
- Vector retrieval, which receives only authorized collection IDs and latest ready version IDs
- User management, collection permission management, embedding index administration

React hiding of buttons is usability only.

### API and Kubernetes security
- Input validation, body limits, stable error codes
- Rate limits on login, upload, chat
- Same-origin CORS policy
- Security headers
- Parameterized SQL
- Safe storage keys derived from IDs
- Audit logs for permission changes and admin bypass
- Least-privilege ServiceAccounts
- Secrets, non-root containers, read-only root filesystems where practical
- NetworkPolicy: only API, worker, and migrate reach Postgres

### Threat model

| Threat | Mitigation |
|---|---|
| Authentication bypass | Argon2id, hashed sessions, expiry, revocation, rate limits |
| Privilege escalation | Server-side global role checks; React is untrusted |
| Unauthorized collection access | Per-user grants; retrieval filtered before vector search |
| Unauthorized download or delete | Version content endpoints re-check collection access |
| Malicious uploads | MIME sniffing, size limits, generated storage keys |
| Prompt injection | Server-side system policy; ignore client system roles; retrieved text treated as untrusted |
| Credential exposure | Secrets, no keys in React, unpublished Postgres, redacted logs |
| CSRF | Token + origin checks on cookie-authenticated writes |
| Admin abuse | Audit every bypass and permission change |
| Version tampering | Immutable version rows; checksum uniqueness per collection |

---

## 6. Local development workflow

1. Leave `rag-course/` untouched.
2. Create Runwell in `runwell/`. Keep `rag-course/` as a local archive.
3. You manage Git, GitHub, and Ollama. Implementation work does not init, stage, commit, push, pull, configure remotes, or operate Ollama. Git identity remains `dani-vaibhav` / `danivaibhav@zohomail.in`.
4. Inner loop on macOS:
   - Go API uses `AI_PROVIDER=ollama` and `http://localhost:11434` when you already have Ollama running
   - Vite may run on its own port and proxy `/api`
   - Default automated tests use mocks and do not need Ollama or OpenAI
5. Cluster loop:
   - Browse `http://runwell.localhost`
   - Traefik routes `/` and `/api`
   - Kubernetes uses `AI_PROVIDER=mock` by default
   - Optional live Ollama from pods is best-effort only and never requires changing Ollama bind settings
6. Local cookies omit `Secure`. CSRF and origin checks stay on.
7. Postgres is reached through ClusterIP inside the cluster, or a localhost-only port-forward during host development.

---

## 7. Kubernetes deployment architecture

M2 created the local `runwell` k3d cluster: 1 server + 3 agents. Traefik serves `http://runwell.localhost`. Placeholder frontend and API routes are in place until later milestones replace them.

```mermaid
flowchart TB
  Browser[Browser http://runwell.localhost]
  LB[k3d load balancer]
  Traefik[Traefik]
  FE[Frontend Service and Nginx]
  API[API Service and Go]
  PG[(Postgres ClusterIP)]
  Mock[Mock providers in process]

  Browser --> LB --> Traefik
  Traefik -->|/| FE
  Traefik -->|/api| API
  API --> PG
  API --> Mock
```

**Placement**
- agent pool `backend`: API, worker
- agent pool `frontend`: Nginx
- agent pool `data`: Postgres, tainted `runwell.io/pool=data:NoSchedule`
- control plane runs no Runwell app pods

**Kubernetes provider default**
- `AI_PROVIDER=mock`
- Readiness does not depend on Ollama
- Optional `AI_PROVIDER=ollama` with `OLLAMA_BASE_URL=http://host.k3d.internal:11434` only when that path already works
- Production overlay sets `AI_PROVIDER=openai`

**Ingress**
- Host: `runwell.localhost`
- `/api` → `api` Service
- `/` → `frontend` Service
- Frontend Nginx serves hashed assets with long cache and `index.html` with no-cache
- SPA fallback to `index.html`

**Storage limitations**
- k3d local-path volumes are node-bound
- Cluster deletion loses data unless dumped
- Local backup: `pg_dump` plus upload volume copy

---

## 8. M1–M12 implementation roadmap

Git, GitHub, cluster creation, and Ollama remain user-owned. After each later milestone, implementation will stop with a summary and a suggested commit message.

### M1 — Repository foundation
- **Objective:** Create a clean `runwell/` tree and leave `rag-course/` unchanged.
- **Scope:** Directories, `go.mod` module `github.com/dani-vaibhav/runwell`, frontend scaffold, env examples, gitignore.
- **Acceptance:** `rag-course/` byte-for-byte untouched; Runwell builds; no course assets copied.
- **Done:** Separate tree exists and contains no course branding or source.

### M2 — k3d foundation
- **Objective:** Local cluster topology, Traefik, `runwell.localhost`, mock-provider default.
- **Scope:** Namespace, labels, taints, Ingress, baseline NetworkPolicy.
- **Acceptance:** `/` and `/api` routes exist; cluster does not require Ollama.
- **Done:** Documented topology matches the approved local access model.

### M3 — Go backend boundaries
- **Objective:** API skeleton, config, logging, health, shutdown.
- **Module:** all imports use `github.com/dani-vaibhav/runwell/...`
- **Done:** Host and container API serve `/healthz`.

### M4 — Authentication and authorization
- **Depends on:** Postgres from M6 for persisted users and grants. Practical order: M3 → M6 → M4.
- **Scope:** Sessions, CSRF, origin checks, global roles, collection permissions, audit.
- **Tests:** permission matrix, collection isolation, admin bypass audit.
- **Done:** Go rejects unauthorized collection, download, upload, and retrieval.
- **M4 note:** The auth database slice, sessions, and collection grants are in place. Document versions and pgvector remain M6.

### M5 — Providers and embedding identity
- **Scope:** Mock, Ollama, OpenAI adapters; embedding-space identity.
- **Acceptance:** Kubernetes default mock; host Ollama URL is localhost; production OpenAI.
- **Done:** RAG code depends only on provider ports.

### M6 — Database, versions, pgvector
- **Scope:** Schema including `document_versions`, checksum uniqueness, current ready pointer, StatefulSet, migrations.
- **Done:** Immutable versions persist; retrieval can target latest ready versions.
- **M6 note:** Asynchronous upload jobs remain M8. Default retrieval already filters authorized collections and `current_ready_version_id`.

### M7 — React frontend
- **Scope:** Same-origin SPA at `http://runwell.localhost`.
- **Done:** UI talks only to `/api`; cookies and CSRF work on local HTTP.

### M8 — Asynchronous ingestion
- **Scope:** `202` new versions, `200` checksum reuse, jobs bound to `document_version_id`, activation transaction.
- **Done:** Feature 1 complete with version history.

### M9 — Conversations, SSE, citations
- **Scope:** Server-side history, collection-authorized retrieval of latest ready versions, citations.
- **Done:** Feature 2 complete.

### M10 — Embedding migration and evaluation
- **Scope:** Reindex lifecycle, rollback, synthetic ops eval set.
- **Done:** Spaces never mix; eval runs on mocks by default.

### M11 — Hardening, observability, testing
- **Scope:** Headers, rate limits, NetworkPolicies, audit completeness, CI without paid APIs.
- **Done:** Threat-model controls verified.

### M12 — Helm, CI/CD, Argo CD
- **Scope:** Chart, pipelines, GitOps manifests. Git operations remain yours.
- **Done:** Repeatable deploy path documented and templated.

---

## 9. Acceptance criteria and Definition of Done

A milestone is done only when:
- Scope items exist in `runwell/`, not in `rag-course/`
- Automated tests for that milestone pass
- Manual checks listed for that milestone pass
- No secrets are committed
- No course code or assets are copied
- Remaining issues are listed
- A suggested commit message is provided
- Work stops for approval

**Product-level acceptance**
- Same-origin Traefik routing works on `http://runwell.localhost`
- Local cookies are HttpOnly and not Secure; production design requires Secure + HTTPS
- Kubernetes default AI path works with mocks
- Host development can use Ollama at `localhost:11434` when you run it
- Collection authorization happens before retrieval
- Checksum reuse and immutable versioning behave as specified
- Default answers retrieve only the latest ready version
- Admin permission changes and bypasses are audited

---

## 10. Risks and trade-offs

**Risks**
- Docker engine availability still gates M2
- Optional cluster-to-Ollama may fail because Ollama defaults to localhost bind; this is accepted because cluster default is mock
- local-path storage is node-bound and lost on cluster delete
- Global Viewer plus collection editor grant is intentionally read-only; this must stay consistent in tests
- Checksum reuse across different filenames in one collection can surprise users; the API must return the existing document identity clearly

**Trade-offs**
- Mock providers in Kubernetes make local cluster demos independent of Ollama, while live local model answers happen on host-run Go
- Immutable versions use more storage and simplify audit and rollback
- Latest-ready retrieval can hide a newer failed upload, which is the intended safety behavior
- Per-user collection grants are more work than role-only access and prevent cross-team leakage
- Preserving `rag-course/` avoids accidental publication and delays archive cleanup until Runwell is verified

**Consistency checks completed**
- Traefik same-origin matches cookie CSRF design
- Local HTTP matches Secure-cookie exception
- Mock Kubernetes default matches “do not change Ollama”
- Version tables match ingest jobs and retrieval rules
- Collection grants are applied before vector search
- `rag-course/` remains outside the Runwell tree
- Course directory is not part of M1 source generation
- No remaining references to the incorrect module path
- All seven architecture decisions remain intact
- Go module path is `github.com/dani-vaibhav/runwell`

---

## Embedding, RAG, and production notes retained

Embedding migration still creates a new index, re-embeds into a new physical table, validates, switches active index transactionally, retains the previous index for rollback, and cleans up only by explicit action. Retrieval always uses the active space and latest ready document versions in authorized collections.

RAG evaluation still measures precision, recall, citation correctness, relevance, hallucination rate, and latency on a synthetic operations dataset. Default evaluation uses mocks.

Production evolution still moves from k3d and local-path storage to multi-node Kubernetes, HTTPS, OpenAI, managed Postgres, object storage, Helm, and Argo CD.

---

## Implementation gate

M1 is approved. Later milestones still stop for review after completion.  
Git, GitHub, Docker, Kubernetes, and Ollama operations remain user-owned except for project-local builds required by an approved milestone.
