#!/usr/bin/env bash
set -euo pipefail

NAMESPACE="${NAMESPACE:-runwell}"
RELEASE="${RELEASE:-runwell}"

annotate() {
  local kind="$1"
  local name="$2"
  kubectl -n "${NAMESPACE}" annotate --overwrite "${kind}" "${name}" \
    meta.helm.sh/release-name="${RELEASE}" \
    meta.helm.sh/release-namespace="${NAMESPACE}" >/dev/null
  kubectl -n "${NAMESPACE}" label --overwrite "${kind}" "${name}" \
    app.kubernetes.io/managed-by=Helm >/dev/null
}

if ! kubectl get namespace "${NAMESPACE}" >/dev/null 2>&1; then
  echo "namespace ${NAMESPACE} does not exist" >&2
  exit 1
fi

kubectl annotate --overwrite namespace "${NAMESPACE}" \
  meta.helm.sh/release-name="${RELEASE}" \
  meta.helm.sh/release-namespace="${NAMESPACE}" >/dev/null
kubectl label --overwrite namespace "${NAMESPACE}" \
  app.kubernetes.io/managed-by=Helm >/dev/null

for name in runwell-api runwell-frontend runwell-worker runwell-migrate runwell-postgres; do
  if kubectl -n "${NAMESPACE}" get serviceaccount "${name}" >/dev/null 2>&1; then
    annotate serviceaccount "${name}"
  fi
done

for name in runwell-config; do
  if kubectl -n "${NAMESPACE}" get configmap "${name}" >/dev/null 2>&1; then
    annotate configmap "${name}"
  fi
done

if kubectl -n "${NAMESPACE}" get secret runwell-secret >/dev/null 2>&1; then
  annotate secret runwell-secret
fi

for name in api frontend postgres; do
  if kubectl -n "${NAMESPACE}" get service "${name}" >/dev/null 2>&1; then
    annotate service "${name}"
  fi
done

for name in runwell-api runwell-frontend runwell-worker; do
  if kubectl -n "${NAMESPACE}" get deployment "${name}" >/dev/null 2>&1; then
    annotate deployment "${name}"
  fi
done

if kubectl -n "${NAMESPACE}" get statefulset runwell-postgres >/dev/null 2>&1; then
  annotate statefulset runwell-postgres
fi

if kubectl -n "${NAMESPACE}" get pvc runwell-uploads >/dev/null 2>&1; then
  annotate pvc runwell-uploads
fi

if kubectl -n "${NAMESPACE}" get pvc data-runwell-postgres-0 >/dev/null 2>&1; then
  annotate pvc data-runwell-postgres-0
fi

if kubectl -n "${NAMESPACE}" get hpa runwell-frontend >/dev/null 2>&1; then
  annotate hpa runwell-frontend
fi

if kubectl -n "${NAMESPACE}" get ingress runwell >/dev/null 2>&1; then
  annotate ingress runwell
fi

while IFS= read -r name; do
  [[ -n "${name}" ]] || continue
  annotate networkpolicy "${name}"
done < <(kubectl -n "${NAMESPACE}" get networkpolicy -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}')

echo "annotated existing ${NAMESPACE} resources for Helm release ${RELEASE}"
