#!/usr/bin/env bash
# Run the unit tests of the web part (webapp-test/) with Node in a pinned Docker image; no Node on the host.
# Run: mattermost-plugin/jstest.sh
set -euo pipefail
cd "$(dirname "$0")"
IMAGE=node:22.14.0-bookworm-slim@sha256:1c18d9ab3af4585870b92e4dbc5cac5a0dc77dd13df1a5905cea89fc720eb05b
exec "${DOCKER:-docker}" run --rm --user "$(id -u):$(id -g)" -v "$PWD:/plugin:ro" -w /plugin --network none "$IMAGE" node --test "webapp-test/*.test.js"
