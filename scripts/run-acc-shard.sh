#!/bin/bash
# Run one shard of the acceptance suite.
# Usage: ./scripts/run-acc-shard.sh serial|parallel
#
# Go runs every test that does not call t.Parallel() one at a time, before any
# parallel test starts. In the full suite that serial phase takes over two hours
# (app service, free tier, private endpoint and replication tests), which leaves
# too little of the timeout for the parallel phase. Running the two shards as
# separate processes at the same time removes that wait:
#
#   serial    the tests that do not run in parallel   (go test -run LIST)
#   parallel  every other test                         (go test -skip LIST)
#
# Both shards use the same list, so every test runs in exactly one of them. A
# test the list gets wrong still runs; it only makes the shards less balanced.
#
# Rule for every acceptance test: do not rely on another test's side effects.
# In `make testacc` the serial tests always finish before the parallel tests
# start, so a parallel test can pass by accident because a serial test left a
# resource or a setting behind. In the shards they run in different processes,
# against different resources, and that test fails. Create or set what the test
# needs in the test itself.
#
# Each shard is its own `go test` process, so each runs TestMain and creates its
# own project, cluster, app service and App Endpoint, and tears down only what it
# created. TF_ACC_SHARD gives each shard its own project name, so when the
# project quota is full a shard can only reuse a project of its own shard and
# never the one its sibling is about to delete. The script refuses to run when
# TF_VAR_project_id, TF_VAR_cluster_id or TF_VAR_app_service_id is set: both
# shards would then use the same resources, and the serial tests are serial
# because they change those resources, so the parallel shard would see them
# change.

set -e
set -o pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

SHARD="$1"
if [ "$SHARD" != "serial" ] && [ "$SHARD" != "parallel" ]; then
    echo "Usage: $0 serial|parallel"
    exit 1
fi

if [ -z "$TF_VAR_auth_token" ] || [ -z "$TF_VAR_host" ] || [ -z "$TF_VAR_organization_id" ]; then
    echo "ERROR: Required environment variables not set"
    echo "Please export: TF_VAR_auth_token, TF_VAR_host, TF_VAR_organization_id"
    exit 1
fi

for var in TF_VAR_project_id TF_VAR_cluster_id TF_VAR_app_service_id; do
    if [ -n "${!var}" ]; then
        echo "ERROR: $var is set. Both shards would use the same resource, and the serial"
        echo "shard changes it while the parallel shard runs. Unset it so each shard"
        echo "creates its own, or run 'make testacc' to reuse it."
        exit 1
    fi
done

# The serial tests are the Test functions whose body neither calls
# resource.ParallelTest nor t.Parallel. This reads the declarations rather than
# running `go test -list`, because TestMain creates real Capella resources before
# the testing framework handles -list. It relies on gofmt layout: a function
# starts with `func TestX(t *testing.T)` and ends at the first `}` in column one.
# A test that only reaches ParallelTest through a helper is counted as serial and
# runs in the serial shard, where it still runs in parallel.
#
# Every test in a file that manages couchbase-capella_user also goes to the
# serial shard, parallel or not. Concurrent user deletes in one organization
# return HTTP 500, which is why the organization role user tests are serial. In
# one process they finish before the parallel user tests start; both shards use
# the same organization, so splitting them would let the deletes overlap.
USER_TEST_FILES="$(grep -l -E 'couchbase-capella_user[.\"]' acceptance_tests/*_test.go | paste -sd ' ' -)"
SERIAL_TESTS="$(awk -v user_files=" $USER_TEST_FILES " '
    /^func Test[A-Za-z0-9_]+\(t \*testing\.T\)/ {
        match($0, /Test[A-Za-z0-9_]+/)
        name = substr($0, RSTART, RLENGTH)
        parallel = 0
        next
    }
    name != "" && /resource\.ParallelTest\(|t\.Parallel\(\)/ { parallel = 1 }
    name != "" && /^}/ {
        if (!parallel || index(user_files, " " FILENAME " ")) print name
        name = ""
    }
' acceptance_tests/*_test.go | sort -u)"

if [ -z "$SERIAL_TESTS" ]; then
    echo "ERROR: found no serial tests in acceptance_tests/. The detection is broken;"
    echo "the parallel shard would run everything and the serial shard nothing."
    exit 1
fi

PATTERN="^($(printf '%s\n' "$SERIAL_TESTS" | paste -sd '|' -))\$"
SERIAL_COUNT="$(printf '%s\n' "$SERIAL_TESTS" | grep -c .)"

if [ "$SHARD" = "serial" ]; then
    SELECT=(-run "$PATTERN")
else
    SELECT=(-skip "$PATTERN")
fi

# Each shard gets the full timeout of `make testacc`; they run side by side.
TEST_TIMEOUT="${TEST_TIMEOUT:-240m}"

echo "=========================================="
echo "Acceptance shard: $SHARD"
echo "Serial tests ($SERIAL_COUNT), run by the serial shard and skipped by the parallel shard:"
printf '  %s\n' $SERIAL_TESTS
echo "Timeout: $TEST_TIMEOUT"
echo "=========================================="

TF_ACC=1 TF_ACC_SHARD="$SHARD" go test -timeout="$TEST_TIMEOUT" -v ./acceptance_tests/ "${SELECT[@]}"
