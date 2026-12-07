#!/usr/bin/env bash
# Pack a plugin tarball from a staged tree. Run: mattermost-plugin/pack.sh <stage-dir> <out.tar.gz>
# <stage-dir> holds plugin.json, webapp/ and server/dist/. The archive root is the plugin id, and every directory has its
# own entry: Mattermost extracts without creating missing parent directories, so a file entry alone is not enough.
set -euo pipefail
stage=${1:?stage dir}; out=${2:?output tarball}
id=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["id"])' "$stage/plugin.json")
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
mkdir -p "$work/$id" "$(dirname "$out")"
cp -r "$stage/." "$work/$id/"
rm -f "$out"
# Reproducible: modes, owner, mtime and name order are fixed, and gzip stores no name or time.
find "$work/$id" -type d -exec chmod 0755 {} +
find "$work/$id" -type f -exec chmod 0644 {} +
[ ! -d "$work/$id/server/dist" ] || chmod 0755 "$work/$id"/server/dist/*
tar -C "$work" --sort=name --owner=0 --group=0 --numeric-owner --mtime='2000-01-01 00:00:00 UTC' -cf - "$id" | gzip -n >"$out"
