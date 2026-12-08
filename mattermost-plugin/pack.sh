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
# Python's tarfile instead of tar: BSD tar (macOS) has no --sort/--owner, so one portable writer keeps the bytes the same everywhere.
python3 - "$work" "$id" "$out" <<'PY'
import gzip, io, os, sys, tarfile
work, pid, out = sys.argv[1:4]
names = []
for root, dirs, files in os.walk(os.path.join(work, pid)):
    names += [os.path.join(root, n) for n in dirs + files]
names = sorted([os.path.join(work, pid)] + names, key=lambda p: os.path.relpath(p, work).encode())
buf = io.BytesIO()
with tarfile.open(fileobj=buf, mode="w", format=tarfile.GNU_FORMAT) as tf:
    for p in names:
        rel = os.path.relpath(p, work)
        info = tf.gettarinfo(p, arcname=rel)
        info.uid = info.gid = 0; info.uname = info.gname = ""; info.mtime = 946684800
        info.mode = 0o755 if os.path.isdir(p) or os.access(p, os.X_OK) else 0o644
        if info.isdir():
            tf.addfile(info)
        else:
            with open(p, "rb") as f:
                tf.addfile(info, f)
with open(out, "wb") as raw:
    with gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=0) as gz:
        gz.write(buf.getvalue())
PY
