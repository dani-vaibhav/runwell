#!/usr/bin/env bash
set -euo pipefail

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

origin="http://runwell.localhost"
cookie_jar="$(mktemp)"
upload_file="$(mktemp)"
trap 'rm -f "${cookie_jar}" "${upload_file}"' EXIT

login_body="$(curl -fsS -c "${cookie_jar}" -H "Origin: ${origin}" -H 'Content-Type: application/json' \
  -d '{"email":"editor@runwell.local","password":"runwell-dev"}' \
  "${origin}/api/v1/auth/login")"
csrf_token="$(printf '%s' "${login_body}" | sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p')"
[[ -n "${csrf_token}" ]] || fail "editor login did not return a CSRF token"

collections_body="$(curl -fsS -b "${cookie_jar}" "${origin}/api/v1/collections")"
support_id="$(printf '%s' "${collections_body}" | sed -n 's/.*"id":"\([^"]*\)".*"slug":"support-runbooks".*/\1/p')"
if [[ -z "${support_id}" ]]; then
  support_id="$(printf '%s' "${collections_body}" | sed -n 's/.*"slug":"support-runbooks".*"id":"\([^"]*\)".*/\1/p')"
fi
[[ -n "${support_id}" ]] || fail "could not parse the support collection id"

printf 'E2E runbook: drain the payments queue before restarting the worker.\n' > "${upload_file}"
upload_body="$(curl -fsS -b "${cookie_jar}" -H "Origin: ${origin}" -H "X-CSRF-Token: ${csrf_token}" \
  -F "file=@${upload_file};filename=e2e-payments.md;type=text/markdown" \
  "${origin}/api/v1/collections/${support_id}/documents")"
echo "${upload_body}" | grep -q '"status":"queued"' || echo "${upload_body}" | grep -q '"reused":true' || fail "upload did not queue or reuse a version"

job_id="$(printf '%s' "${upload_body}" | sed -n 's/.*"job_id":"\([^"]*\)".*/\1/p')"
if [[ -n "${job_id}" ]]; then
  job_ok=0
  for _ in $(seq 1 30); do
    job_body="$(curl -fsS -b "${cookie_jar}" "${origin}/api/v1/ingest-jobs/${job_id}")"
    if echo "${job_body}" | grep -q '"status":"succeeded"'; then
      job_ok=1
      break
    fi
    if echo "${job_body}" | grep -q '"status":"failed"'; then
      fail "ingest job failed: ${job_body}"
    fi
    sleep 1
  done
  [[ "${job_ok}" == "1" ]] || fail "ingest job did not succeed"
fi

documents_body="$(curl -fsS -b "${cookie_jar}" "${origin}/api/v1/collections/${support_id}/documents")"
echo "${documents_body}" | grep -q 'e2e-payments.md' || fail "uploaded document is missing from the collection"

echo "end-to-end upload flow passed"
