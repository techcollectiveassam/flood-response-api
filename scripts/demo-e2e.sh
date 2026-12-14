#!/usr/bin/env bash
set -euo pipefail

# Integration test for `make demo-setup`. Runs against an isolated compose
# project so it never touches the dev database. The dataset cache is shared
# with the dev stack through the bind-mounted repository, so repeat runs do not
# download the 18 MB source again.

E2E_PROJECT="${DEMO_E2E_PROJECT:-flood-demo-e2e}"
COMPOSE=(docker compose -p "${E2E_PROJECT}" -f docker-compose.yml -f docker-compose.e2e.yml)
WORK_DIR="$(mktemp -d)"

cleanup() {
  local status=$?
  "${COMPOSE[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
  rm -rf "${WORK_DIR}"
  exit "${status}"
}
trap cleanup EXIT

db_query() {
  "${COMPOSE[@]}" exec -T db sh -c \
    'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -tAc "$1"' sh "$1"
}

run_demo() {
  "${COMPOSE[@]}" exec -T app go run ./cmd/demo-setup "$@" | tee "${WORK_DIR}/demo.out"
}

assert_count() {
  local label=$1
  local query=$2
  local min=$3
  local max=$4
  local value
  value="$(db_query "${query}" | tr -d '[:space:]')"
  if ! [[ "${value}" =~ ^[0-9]+$ ]]; then
    echo "ERROR: ${label} count is not a number: ${value}" >&2
    exit 1
  fi
  if ((value < min || value > max)); then
    echo "ERROR: ${label} count = ${value}, want between ${min} and ${max}" >&2
    exit 1
  fi
  echo "  ${label}: ${value}"
}

snapshot_counts() {
  db_query "
    SELECT
      (SELECT count(*) FROM demo_datasets) || ':' ||
      (SELECT count(*) FROM demo_records) || ':' ||
      (SELECT count(*) FROM affected_areas a
        JOIN disasters d ON d.id = a.disaster_id
        WHERE d.ref_id = '${REF_ID}') || ':' ||
      (SELECT count(*) FROM affected_area_reports r
        JOIN affected_areas a ON a.id = r.area_id
        JOIN disasters d ON d.id = a.disaster_id
        WHERE d.ref_id = '${REF_ID}') || ':' ||
      (SELECT count(*) FROM sos_requests s
        JOIN disasters d ON d.id = s.disaster_id
        WHERE d.ref_id = '${REF_ID}') || ':' ||
      (SELECT count(*) FROM relief_requests r
        JOIN disasters d ON d.id = r.disaster_id
        WHERE d.ref_id = '${REF_ID}')
  " | tr -d '[:space:]'
}

api_get() {
  "${COMPOSE[@]}" exec -T app wget -qO- "http://127.0.0.1:8080$1"
}

assert_api_contains() {
  local path=$1
  local pattern=$2
  local body
  body="$(api_get "${path}")"
  if ! grep -q "${pattern}" <<<"${body}"; then
    echo "ERROR: ${path} response does not contain ${pattern}" >&2
    echo "${body}" >&2
    exit 1
  fi
}

echo "==> Starting database and applying migrations (project: ${E2E_PROJECT})"
"${COMPOSE[@]}" run --rm migrate up

echo "==> Starting API service"
"${COMPOSE[@]}" up -d app

echo "==> Waiting for API to become healthy"
for attempt in $(seq 1 60); do
  if "${COMPOSE[@]}" exec -T app wget -qO- http://127.0.0.1:8080/health 2>/dev/null | grep -q '"status":"ok"'; then
    echo "API is healthy (attempt ${attempt})"
    break
  fi
  if [ "${attempt}" -eq 60 ]; then
    echo "ERROR: API did not become healthy in time" >&2
    exit 1
  fi
  sleep 1
done

echo "==> Seeding demo data"
run_demo
REF_ID="$(sed -n 's/^  disaster ref_id: //p' "${WORK_DIR}/demo.out" | head -n 1)"
if [ -z "${REF_ID}" ]; then
  echo "ERROR: demo setup did not print a disaster ref_id" >&2
  exit 1
fi

echo "==> Checking seeded row counts"
assert_count "demo datasets" "SELECT count(*) FROM demo_datasets" 1 1
assert_count "demo records" "SELECT count(*) FROM demo_records" 50 200
assert_count "affected areas" "SELECT count(*) FROM affected_areas a JOIN disasters d ON d.id = a.disaster_id WHERE d.ref_id = '${REF_ID}'" 6 15
assert_count "affected-area reports" "SELECT count(*) FROM affected_area_reports r JOIN affected_areas a ON a.id = r.area_id JOIN disasters d ON d.id = a.disaster_id WHERE d.ref_id = '${REF_ID}'" 6 100
assert_count "SOS requests" "SELECT count(*) FROM sos_requests s JOIN disasters d ON d.id = s.disaster_id WHERE d.ref_id = '${REF_ID}'" 25 35
assert_count "relief requests" "SELECT count(*) FROM relief_requests r JOIN disasters d ON d.id = r.disaster_id WHERE d.ref_id = '${REF_ID}'" 30 40
assert_count "relief categories" "SELECT count(*) FROM relief_request_categories c JOIN disasters d ON d.id = c.disaster_id WHERE d.ref_id = '${REF_ID}'" 6 6
assert_count "command centers" "SELECT count(*) FROM command_centers c JOIN disasters d ON d.id = c.disaster_id WHERE d.ref_id = '${REF_ID}'" 1 1

echo "==> Inserting a non-demo sentinel disaster"
db_query "INSERT INTO disasters (name, status) VALUES ('Non-demo sentinel disaster', 'resolved')" >/dev/null
assert_count "non-demo disasters" "SELECT count(*) FROM disasters WHERE name = 'Non-demo sentinel disaster'" 1 1

FIRST_SNAPSHOT="$(snapshot_counts)"

echo "==> Re-running demo setup (must be idempotent)"
run_demo
if ! grep -q "already applied" "${WORK_DIR}/demo.out"; then
  echo "ERROR: second demo setup did not report that the dataset was already applied" >&2
  exit 1
fi
SECOND_SNAPSHOT="$(snapshot_counts)"
if [ "${FIRST_SNAPSHOT}" != "${SECOND_SNAPSHOT}" ]; then
  echo "ERROR: re-running demo setup changed row counts (${FIRST_SNAPSHOT} -> ${SECOND_SNAPSHOT})" >&2
  exit 1
fi
assert_count "non-demo disasters after re-run" "SELECT count(*) FROM disasters WHERE name = 'Non-demo sentinel disaster'" 1 1

echo "==> Resetting and reseeding demo data"
run_demo --reset
if ! grep -q "demo setup complete" "${WORK_DIR}/demo.out"; then
  echo "ERROR: demo reset did not complete" >&2
  exit 1
fi
THIRD_SNAPSHOT="$(snapshot_counts)"
if [ "${FIRST_SNAPSHOT}" != "${THIRD_SNAPSHOT}" ]; then
  echo "ERROR: demo reset changed the seeded row counts (${FIRST_SNAPSHOT} -> ${THIRD_SNAPSHOT})" >&2
  exit 1
fi
assert_count "test disasters with the demo ref_id" "SELECT count(*) FROM disasters WHERE ref_id = '${REF_ID}'" 1 1
assert_count "non-demo disasters after reset" "SELECT count(*) FROM disasters WHERE name = 'Non-demo sentinel disaster'" 1 1

echo "==> Smoke-testing the API"
assert_api_contains "/api/v1/disasters/${REF_ID}" "Assam Floods 2022"
assert_api_contains "/api/v1/disasters/${REF_ID}/command-center" "Emergency Operations Centre"
assert_api_contains "/api/v1/affected-areas?limit=100" "\[DEMO\]"
assert_api_contains "/api/v1/sos?limit=100" "\[DEMO\]"

RELIEF_REF="$(db_query "SELECT ref_id FROM relief_requests WHERE disaster_id = (SELECT id FROM disasters WHERE ref_id = '${REF_ID}') LIMIT 1" | tr -d '[:space:]')"
if [ -z "${RELIEF_REF}" ]; then
  echo "ERROR: no demo relief request was found" >&2
  exit 1
fi
assert_api_contains "/api/v1/relief-requests/${RELIEF_REF}" "\[DEMO\]"

echo "==> Removing demo data without reseeding"
run_demo --remove
if ! grep -q "removed demo data for assam-2022" "${WORK_DIR}/demo.out"; then
  echo "ERROR: demo remove did not report removal" >&2
  exit 1
fi
assert_count "demo datasets after remove" "SELECT count(*) FROM demo_datasets" 0 0
assert_count "demo records after remove" "SELECT count(*) FROM demo_records" 0 0
assert_count "affected areas after remove" "SELECT count(*) FROM affected_areas a JOIN disasters d ON d.id = a.disaster_id WHERE d.ref_id = '${REF_ID}'" 0 0
assert_count "affected-area reports after remove" "SELECT count(*) FROM affected_area_reports r JOIN affected_areas a ON a.id = r.area_id JOIN disasters d ON d.id = a.disaster_id WHERE d.ref_id = '${REF_ID}'" 0 0
assert_count "SOS requests after remove" "SELECT count(*) FROM sos_requests s JOIN disasters d ON d.id = s.disaster_id WHERE d.ref_id = '${REF_ID}'" 0 0
assert_count "relief requests after remove" "SELECT count(*) FROM relief_requests r JOIN disasters d ON d.id = r.disaster_id WHERE d.ref_id = '${REF_ID}'" 0 0
assert_count "relief categories after remove" "SELECT count(*) FROM relief_request_categories c JOIN disasters d ON d.id = c.disaster_id WHERE d.ref_id = '${REF_ID}'" 0 0
assert_count "command centers after remove" "SELECT count(*) FROM command_centers c JOIN disasters d ON d.id = c.disaster_id WHERE d.ref_id = '${REF_ID}'" 0 0
assert_count "non-demo disasters after remove" "SELECT count(*) FROM disasters WHERE name = 'Non-demo sentinel disaster'" 1 1

echo "==> Verifying the bookkeeping migration Down deletes demo rows"
run_demo
"${COMPOSE[@]}" run --rm migrate down
assert_count "demo disasters after migration Down" "SELECT count(*) FROM disasters WHERE name LIKE '[DEMO]%'" 0 0
assert_count "demo bookkeeping table removed" "SELECT (to_regclass('public.demo_datasets') IS NULL)::int" 1 1
assert_count "non-demo disasters after migration Down" "SELECT count(*) FROM disasters WHERE name = 'Non-demo sentinel disaster'" 1 1

echo "==> Demo E2E checks passed"
