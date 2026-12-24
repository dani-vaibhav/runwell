#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CLUSTER_CONFIG="${ROOT}/deploy/k3d/cluster.yaml"
STORAGE_DIR="${HOME}/.runwell/k3d-storage"

if ! docker info >/dev/null 2>&1; then
  echo "Docker engine is unavailable. Start the local Docker runtime, then rerun this script." >&2
  exit 1
fi

mkdir -p "${STORAGE_DIR}"

if ! k3d cluster list --no-headers 2>/dev/null | awk '{print $1}' | grep -qx runwell; then
  k3d cluster create --config "${CLUSTER_CONFIG}" --volume "${STORAGE_DIR}:/var/lib/rancher/k3s/storage@all"
else
  echo "k3d cluster runwell already exists"
  kubectl config use-context k3d-runwell >/dev/null
fi

kubectl wait --for=condition=Ready node --all --timeout=180s
kubectl -n kube-system rollout status deploy/traefik --timeout=180s

kubectl label node k3d-runwell-agent-0 runwell.io/pool=backend --overwrite
kubectl label node k3d-runwell-agent-1 runwell.io/pool=frontend --overwrite
kubectl label node k3d-runwell-agent-2 runwell.io/pool=data --overwrite

kubectl taint node k3d-runwell-agent-2 runwell.io/pool=data:NoSchedule --overwrite || true
kubectl taint node k3d-runwell-server-0 node-role.kubernetes.io/control-plane=:NoSchedule --overwrite || true

docker build -t runwell-api:dev "${ROOT}/backend"
k3d image import runwell-api:dev -c runwell >/dev/null
docker build -t runwell-frontend:dev "${ROOT}/frontend"
k3d image import runwell-frontend:dev -c runwell >/dev/null

if ! docker image inspect pgvector/pgvector:pg16 >/dev/null 2>&1; then
  docker pull pgvector/pgvector:pg16
fi
if ! k3d image import pgvector/pgvector:pg16 -c runwell >/dev/null; then
  echo "k3d image import for pgvector/pgvector:pg16 failed; cluster nodes will pull the image if the registry is reachable"
fi

kubectl -n runwell delete job runwell-migrate --ignore-not-found >/dev/null 2>&1 || true
kubectl apply -k "${ROOT}/deploy/k8s/base"
kubectl -n runwell rollout status statefulset/runwell-postgres --timeout=180s
kubectl -n runwell wait --for=condition=complete job/runwell-migrate --timeout=180s
kubectl -n runwell rollout status deploy/runwell-frontend --timeout=180s
kubectl -n runwell rollout status deploy/runwell-api --timeout=180s
kubectl -n runwell rollout status deploy/runwell-worker --timeout=180s

echo "Runwell cluster is ready at http://runwell.localhost"
