# Runwell hardening

M11 adds the threat-model controls that sit on top of authentication, collection authorization, and NetworkPolicy.

## API

- Security headers: `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Permissions-Policy`, `Cross-Origin-Opener-Policy`, `Content-Security-Policy`, and `Cache-Control: no-store`
- Login, upload, and chat rate limits
- Cluster-internal Prometheus metrics at `/metrics`
- Audit events for login, logout, upload, download, delete, chat completion, permission changes, admin bypass, reindex, and rollback

Upload and chat limits default to 30 and 60 requests per minute per user and client IP.

## Frontend

Nginx sends the same browser security headers and a same-origin Content Security Policy. Hashed `/assets/` files are cached. HTML is not stored.

## Kubernetes

- Least-privilege ServiceAccounts with token automount disabled
- Non-root API, worker, migrate, and frontend containers
- Read-only root filesystems with writable `/tmp` and upload volumes
- CPU and memory requests and limits
- Frontend starts at two replicas and can scale to four with HPA
- API stays at one replica because the uploads volume is ReadWriteOnce
- Default-deny NetworkPolicy keeps frontend pods off Postgres

## CI

`.github/workflows/ci.yaml` runs Go tests, frontend tests, and image builds. Tests use mock providers and do not call paid APIs.
