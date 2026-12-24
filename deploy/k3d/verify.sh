#!/usr/bin/env bash
set -euo pipefail

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

kubectl config use-context k3d-runwell >/dev/null

echo "== nodes =="
kubectl get nodes -L runwell.io/pool

agent_count="$(kubectl get nodes -l '!node-role.kubernetes.io/control-plane' --no-headers | wc -l | tr -d ' ')"
[[ "${agent_count}" == "3" ]] || fail "expected 3 worker nodes, found ${agent_count}"

kubectl get node k3d-runwell-agent-0 -o jsonpath='{.metadata.labels.runwell\.io/pool}' | grep -qx backend || fail "agent-0 is not labeled backend"
kubectl get node k3d-runwell-agent-1 -o jsonpath='{.metadata.labels.runwell\.io/pool}' | grep -qx frontend || fail "agent-1 is not labeled frontend"
kubectl get node k3d-runwell-agent-2 -o jsonpath='{.metadata.labels.runwell\.io/pool}' | grep -qx data || fail "agent-2 is not labeled data"

echo "== workload placement =="
kubectl -n runwell get pods -o wide

frontend_nodes="$(kubectl -n runwell get pod -l app.kubernetes.io/name=runwell-frontend -o jsonpath='{range .items[*]}{.spec.nodeName}{"\n"}{end}')"
frontend_count="$(kubectl -n runwell get pod -l app.kubernetes.io/name=runwell-frontend --no-headers | wc -l | tr -d ' ')"
api_node="$(kubectl -n runwell get pod -l app.kubernetes.io/name=runwell-api -o jsonpath='{.items[0].spec.nodeName}')"
worker_node="$(kubectl -n runwell get pod -l app.kubernetes.io/name=runwell-worker -o jsonpath='{.items[0].spec.nodeName}')"
postgres_node="$(kubectl -n runwell get pod -l app.kubernetes.io/name=runwell-postgres -o jsonpath='{.items[0].spec.nodeName}')"
[[ "${frontend_count}" -ge 2 ]] || fail "expected at least 2 frontend pods, found ${frontend_count}"
printf '%s\n' "${frontend_nodes}" | grep -vq '^k3d-runwell-agent-1$' && fail "frontend pods are not all on agent-1"
[[ "${api_node}" == "k3d-runwell-agent-0" ]] || fail "api pod is on ${api_node}"
[[ "${worker_node}" == "k3d-runwell-agent-0" ]] || fail "worker pod is on ${worker_node}"
[[ "${postgres_node}" == "k3d-runwell-agent-2" ]] || fail "postgres pod is on ${postgres_node}"

echo "== ingress routes =="
frontend_body="$(curl -fsS -H 'Host: runwell.localhost' http://127.0.0.1/)"
api_body="$(curl -fsS -H 'Host: runwell.localhost' http://127.0.0.1/api/v1/healthz)"
ready_body="$(curl -fsS -H 'Host: runwell.localhost' http://127.0.0.1/api/v1/readyz)"
echo "${frontend_body}" | grep -q 'Runwell' || fail "frontend route did not return the Runwell app"
echo "${api_body}" | grep -q '"status":"ok"' || fail "api health route did not return ok"
echo "${ready_body}" | grep -q '"provider":"mock"' || fail "api ready route did not report the mock provider"
echo "${ready_body}" | grep -q '"version":"0.12.0-m12"' || fail "api ready route did not report M12"

echo "== security headers, metrics, and network isolation =="
api_headers="$(curl -fsS -D - -o /dev/null -H 'Host: runwell.localhost' http://127.0.0.1/api/v1/healthz)"
echo "${api_headers}" | grep -qi 'X-Frame-Options: DENY' || fail "api is missing X-Frame-Options"
echo "${api_headers}" | grep -qi 'X-Content-Type-Options: nosniff' || fail "api is missing X-Content-Type-Options"
echo "${api_headers}" | grep -qi 'Content-Security-Policy:' || fail "api is missing Content-Security-Policy"
frontend_headers="$(curl -fsS -D - -o /dev/null -H 'Host: runwell.localhost' http://127.0.0.1/)"
echo "${frontend_headers}" | grep -qi 'Content-Security-Policy:' || fail "frontend is missing Content-Security-Policy"
echo "${frontend_headers}" | grep -qi 'X-Frame-Options: DENY' || fail "frontend is missing X-Frame-Options"

kubectl -n kube-system delete pod runwell-metrics-check --ignore-not-found >/dev/null
kubectl -n kube-system run runwell-metrics-check --restart=Never --image=curlimages/curl:8.11.1 --command -- sleep 30 >/dev/null
kubectl -n kube-system wait --for=condition=Ready pod/runwell-metrics-check --timeout=60s >/dev/null
metrics_body="$(kubectl -n kube-system exec runwell-metrics-check -- curl -fsS http://api.runwell.svc/metrics)"
kubectl -n kube-system delete pod runwell-metrics-check --ignore-not-found >/dev/null
echo "${metrics_body}" | grep -q 'runwell_http_requests_total' || fail "api metrics endpoint did not return counters"

if kubectl -n runwell exec deploy/runwell-frontend -- nc -z -w 2 postgres 5432; then
  fail "frontend pod reached Postgres"
fi

echo "== authentication and collection isolation =="
unauth_code="$(curl -sS -o /tmp/runwell-unauth.json -w '%{http_code}' -H 'Host: runwell.localhost' http://127.0.0.1/api/v1/collections)"
[[ "${unauth_code}" == "401" ]] || fail "unauthenticated collections returned ${unauth_code}"

cookie_jar="$(mktemp)"
login_body="$(curl -fsS -c "${cookie_jar}" -H 'Host: runwell.localhost' -H 'Origin: http://runwell.localhost' -H 'Content-Type: application/json' \
  -d '{"email":"viewer@runwell.local","password":"runwell-dev"}' \
  http://127.0.0.1/api/v1/auth/login)"
echo "${login_body}" | grep -q '"global_role":"viewer"' || fail "viewer login did not return the viewer role"
csrf_token="$(printf '%s' "${login_body}" | sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p')"
[[ -n "${csrf_token}" ]] || fail "login did not return a CSRF token"

collections_body="$(curl -fsS -b "${cookie_jar}" -H 'Host: runwell.localhost' http://127.0.0.1/api/v1/collections)"
echo "${collections_body}" | grep -q 'support-runbooks' || fail "viewer did not receive the granted support collection"
echo "${collections_body}" | grep -q 'oncall-playbooks' && fail "viewer received an isolated collection"

support_id="$(printf '%s' "${collections_body}" | sed -n 's/.*"id":"\([^"]*\)".*"slug":"support-runbooks".*/\1/p')"
if [[ -z "${support_id}" ]]; then
  support_id="$(printf '%s' "${collections_body}" | sed -n 's/.*"slug":"support-runbooks".*"id":"\([^"]*\)".*/\1/p')"
fi
[[ -n "${support_id}" ]] || fail "could not parse the support collection id"

upload_code="$(curl -sS -o /tmp/runwell-upload.json -w '%{http_code}' -b "${cookie_jar}" \
  -H 'Host: runwell.localhost' -H 'Origin: http://runwell.localhost' -H "X-CSRF-Token: ${csrf_token}" \
  -H 'Content-Type: application/json' -d '{"name":"runbook"}' \
  "http://127.0.0.1/api/v1/collections/${support_id}/documents")"
[[ "${upload_code}" == "403" ]] || fail "viewer upload returned ${upload_code}"

retrieve_code="$(curl -sS -o /tmp/runwell-retrieve.json -w '%{http_code}' -b "${cookie_jar}" \
  -H 'Host: runwell.localhost' -H 'Origin: http://runwell.localhost' -H "X-CSRF-Token: ${csrf_token}" \
  -H 'Content-Type: application/json' -d '{"query":"database"}' \
  "http://127.0.0.1/api/v1/collections/${support_id}/retrieve")"
[[ "${retrieve_code}" == "200" ]] || fail "authorized retrieve returned ${retrieve_code}"
grep -q 'checkout-failover.md' /tmp/runwell-retrieve.json || fail "retrieve did not return the latest ready support runbook"

download_code="$(curl -sS -o /tmp/runwell-download.json -w '%{http_code}' -H 'Host: runwell.localhost' \
  http://127.0.0.1/api/v1/documents/doc/versions/ver/content)"
[[ "${download_code}" == "401" ]] || fail "unauthenticated download returned ${download_code}"
rm -f "${cookie_jar}"

echo "== async ingest, chat, and mock eval =="
editor_jar="$(mktemp)"
editor_login="$(curl -fsS -c "${editor_jar}" -H 'Host: runwell.localhost' -H 'Origin: http://runwell.localhost' -H 'Content-Type: application/json' \
  -d '{"email":"editor@runwell.local","password":"runwell-dev"}' \
  http://127.0.0.1/api/v1/auth/login)"
editor_csrf="$(printf '%s' "${editor_login}" | sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p')"
[[ -n "${editor_csrf}" ]] || fail "editor login did not return a CSRF token"

upload_file="$(mktemp)"
printf 'Payments runbook: restart the payments worker after a queue stall.\n' > "${upload_file}"
upload_body="$(curl -fsS -b "${editor_jar}" \
  -H 'Host: runwell.localhost' -H 'Origin: http://runwell.localhost' -H "X-CSRF-Token: ${editor_csrf}" \
  -F "file=@${upload_file};filename=payments.md;type=text/markdown" \
  "http://127.0.0.1/api/v1/collections/${support_id}/documents")"
echo "${upload_body}" | grep -q '"status":"queued"' || echo "${upload_body}" | grep -q '"reused":true' || fail "editor upload did not queue or reuse a version"
job_id="$(printf '%s' "${upload_body}" | sed -n 's/.*"job_id":"\([^"]*\)".*/\1/p')"
if [[ -n "${job_id}" ]]; then
  job_ok=0
  for _ in $(seq 1 30); do
    job_body="$(curl -fsS -b "${editor_jar}" -H 'Host: runwell.localhost' "http://127.0.0.1/api/v1/ingest-jobs/${job_id}")"
    if echo "${job_body}" | grep -q '"status":"succeeded"'; then
      job_ok=1
      break
    fi
    sleep 1
  done
  [[ "${job_ok}" == "1" ]] || fail "ingest job did not succeed"
fi

chat_body="$(curl -fsS -N -b "${editor_jar}" \
  -H 'Host: runwell.localhost' -H 'Origin: http://runwell.localhost' -H "X-CSRF-Token: ${editor_csrf}" \
  -H 'Content-Type: application/json' -d '{"question":"How do I restore checkout after a database failover?"}' \
  "http://127.0.0.1/api/v1/collections/${support_id}/chat")"
echo "${chat_body}" | grep -q 'event: citation' || fail "chat did not stream citations"
echo "${chat_body}" | grep -q 'event: done' || fail "chat did not complete"

admin_jar="$(mktemp)"
admin_login="$(curl -fsS -c "${admin_jar}" -H 'Host: runwell.localhost' -H 'Origin: http://runwell.localhost' -H 'Content-Type: application/json' \
  -d '{"email":"admin@runwell.local","password":"runwell-dev"}' \
  http://127.0.0.1/api/v1/auth/login)"
admin_csrf="$(printf '%s' "${admin_login}" | sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p')"
eval_body="$(curl -fsS -b "${admin_jar}" \
  -H 'Host: runwell.localhost' -H 'Origin: http://runwell.localhost' -H "X-CSRF-Token: ${admin_csrf}" \
  -H 'Content-Type: application/json' -d '{}' \
  http://127.0.0.1/api/v1/admin/eval)"
echo "${eval_body}" | grep -q '"recall"' || fail "mock eval did not return metrics"
audit_body="$(curl -fsS -b "${admin_jar}" -H 'Host: runwell.localhost' http://127.0.0.1/api/v1/admin/audit)"
echo "${audit_body}" | grep -q 'auth.login' || fail "login was not audited"
echo "${audit_body}" | grep -q 'document.upload' || fail "upload was not audited"
echo "${audit_body}" | grep -q 'chat.complete' || fail "chat was not audited"
rm -f "${editor_jar}" "${admin_jar}" "${upload_file}"

echo "== host.k3d.internal DNS =="
kubectl -n default run dns-check --rm -i --restart=Never --image=busybox:1.36 -- nslookup host.k3d.internal

echo "== optional Ollama reachability from cluster =="
if kubectl -n default run ollama-check --rm -i --restart=Never --image=curlimages/curl:8.11.1 -- \
  curl -fsS --max-time 3 http://host.k3d.internal:11434/api/tags >/dev/null; then
  echo "Ollama is reachable from the cluster without configuration changes"
else
  echo "Ollama is not reachable from the cluster; this is acceptable because AI_PROVIDER=mock"
fi

echo "cluster verification passed"
