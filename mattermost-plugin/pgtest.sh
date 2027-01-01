#!/usr/bin/env bash
# Run the Go tests of the SQL store against a throw-away PostgreSQL in Docker (the plain `go test` skips them).
# Run: mattermost-plugin/pgtest.sh
set -euo pipefail
cd "$(dirname "$0")"
IMAGE=golang:1.26.10-bookworm@sha256:5de7c99eb78ca5e515a4c340235d0955ec5964a5071c492c15503d7c267da473
PG=${PG_IMAGE:-postgres:17-alpine}
DOCKER=${DOCKER:-docker}
CACHE=${XDG_CACHE_HOME:-$HOME/.cache}/ai-playbooks-plugin
mkdir -p "$CACHE/go-build" "$CACHE/go-mod"
db=aipb-pgtest-db-$$   # on the default bridge: no new network, so no new address pool
cleanup() { "$DOCKER" rm -f "$db" >/dev/null 2>&1 || true; }
trap cleanup EXIT
"$DOCKER" run -d --name "$db" -e POSTGRES_PASSWORD=test -e POSTGRES_DB=aipb "$PG" >/dev/null
for _ in $(seq 60); do "$DOCKER" exec "$db" pg_isready -U postgres -d aipb >/dev/null 2>&1 && break; sleep 1; done
ip=$("$DOCKER" inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$db")
"$DOCKER" run --rm --user "$(id -u):$(id -g)" -v "$PWD:/repo/mattermost-plugin" -v "$PWD/../tests/vectors:/repo/tests/vectors:ro" -v "$PWD/../tests/samples:/repo/tests/samples:ro" -v "$PWD/../docs/examples:/repo/docs/examples:ro" -v "$CACHE:/cache" -w /repo/mattermost-plugin/server \
  -e HOME=/tmp -e GOCACHE=/cache/go-build -e GOMODCACHE=/cache/go-mod -e CGO_ENABLED=0 \
  -e "AIPB_TEST_PG=postgres://postgres:test@$ip:5432/aipb?sslmode=disable" "$IMAGE" go test -count=1 -v -run 'SQLStore' ./...
