.PHONY: backend-build backend-test frontend-install frontend-build test integration-test e2e-test cluster-up cluster-verify api-image frontend-image postgres-image cluster-api cluster-helm helm-adopt helm-lint helm-template

backend-build:
	cd backend && go build -o bin/runwell-api ./cmd/api
	cd backend && go build -o bin/runwell-worker ./cmd/worker
	cd backend && go build -o bin/runwell-migrate ./cmd/migrate

backend-test:
	cd backend && go test ./...

frontend-install:
	cd frontend && npm install

frontend-build:
	cd frontend && npm run build

test: backend-test
	cd frontend && npm test -- --run

integration-test:
	@kubectl -n runwell port-forward svc/postgres 15432:5432 >/tmp/runwell-pg-forward.log 2>&1 & \
	pid=$$!; \
	trap 'kill $$pid >/dev/null 2>&1 || true' EXIT; \
	for _ in $$(seq 1 40); do nc -z 127.0.0.1 15432 && break; sleep 0.25; done; \
	nc -z 127.0.0.1 15432; \
	cd backend && DATABASE_URL='postgres://runwell:runwell@127.0.0.1:15432/runwell?sslmode=disable' go test ./internal/store/postgres ./internal/httpapi

e2e-test:
	./deploy/k3d/e2e.sh
	./deploy/k3d/verify.sh

cluster-up:
	./deploy/k3d/bootstrap.sh

cluster-verify:
	./deploy/k3d/verify.sh

api-image:
	docker build -t runwell-api:dev ./backend
	k3d image import runwell-api:dev -c runwell

frontend-image:
	docker build -t runwell-frontend:dev ./frontend
	k3d image import runwell-frontend:dev -c runwell

postgres-image:
	docker pull pgvector/pgvector:pg16
	@if ! k3d image import pgvector/pgvector:pg16 -c runwell; then \
		echo "k3d image import for pgvector/pgvector:pg16 failed; cluster nodes will pull the image if the registry is reachable"; \
	fi

helm-lint:
	helm lint deploy/helm/runwell

helm-template:
	helm template runwell deploy/helm/runwell -f deploy/helm/runwell/values-local.yaml

helm-adopt:
	./deploy/helm/adopt.sh

cluster-helm: api-image frontend-image postgres-image helm-adopt
	kubectl -n runwell delete job runwell-migrate --ignore-not-found
	helm upgrade --install runwell deploy/helm/runwell --namespace runwell --create-namespace --force-conflicts -f deploy/helm/runwell/values-local.yaml
	kubectl -n runwell rollout status statefulset/runwell-postgres --timeout=180s
	kubectl -n runwell wait --for=condition=complete job/runwell-migrate --timeout=180s
	kubectl -n runwell rollout restart deploy/runwell-api deploy/runwell-worker deploy/runwell-frontend
	kubectl -n runwell rollout status deploy/runwell-api --timeout=180s
	kubectl -n runwell rollout status deploy/runwell-worker --timeout=180s
	kubectl -n runwell rollout status deploy/runwell-frontend --timeout=180s

cluster-api: api-image frontend-image postgres-image
	kubectl -n runwell delete job runwell-migrate --ignore-not-found
	kubectl apply -k deploy/k8s/base
	kubectl -n runwell rollout status statefulset/runwell-postgres --timeout=180s
	kubectl -n runwell wait --for=condition=complete job/runwell-migrate --timeout=180s
	kubectl -n runwell rollout restart deploy/runwell-api deploy/runwell-worker deploy/runwell-frontend
	kubectl -n runwell rollout status deploy/runwell-api --timeout=180s
	kubectl -n runwell rollout status deploy/runwell-worker --timeout=180s
	kubectl -n runwell rollout status deploy/runwell-frontend --timeout=180s
