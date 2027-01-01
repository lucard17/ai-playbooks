#!/usr/bin/env bash
# Build the Mattermost plugin tarball with no Go on the host: the Go tests, then linux/amd64 and linux/arm64 builds run in
# a pinned Docker image, then pack.sh makes dist/ai-playbooks.tar.gz.
# Run: mattermost-plugin/build.sh
set -euo pipefail
cd "$(dirname "$0")"
# golang 1.26.10 (the public module of Mattermost v0.6.1 needs go >= 1.26.10), pinned by digest.
IMAGE=golang:1.26.10-bookworm@sha256:5de7c99eb78ca5e515a4c340235d0955ec5964a5071c492c15503d7c267da473
DOCKER=${DOCKER:-docker}
# The Go caches live outside the tree: a module cache inside it would put third-party files under the repository tests.
CACHE=${XDG_CACHE_HOME:-$HOME/.cache}/ai-playbooks-plugin
mkdir -p "$CACHE/go-build" "$CACHE/go-mod" server/dist
run() {
  "$DOCKER" run --rm --user "$(id -u):$(id -g)" -v "$PWD:/repo/mattermost-plugin" -v "$PWD/../tests/vectors:/repo/tests/vectors:ro" -v "$PWD/../tests/samples:/repo/tests/samples:ro" -v "$PWD/../docs/examples:/repo/docs/examples:ro" -v "$CACHE:/cache" -w /repo/mattermost-plugin/server \
    -e HOME=/tmp -e GOCACHE=/cache/go-build -e GOMODCACHE=/cache/go-mod -e CGO_ENABLED=0 "$@"
}
test -z "$(run "$IMAGE" gofmt -l .)" || { echo "gofmt: run gofmt -w on server/" >&2; exit 1; }
run "$IMAGE" go test ./...
for arch in amd64 arm64; do
  run -e GOOS=linux -e GOARCH="$arch" "$IMAGE" go build -trimpath -o "dist/plugin-linux-$arch" .
done
stage=$(mktemp -d); trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/server/dist"
cp plugin.json "$stage/" && cp -r webapp "$stage/" && cp server/dist/plugin-linux-* "$stage/server/dist/"
./pack.sh "$stage" dist/ai-playbooks.tar.gz
echo "$PWD/dist/ai-playbooks.tar.gz"
