#!/bin/bash
# Serve all built versions, except the deliberately bad test versions 4 and 5,
# at the address that development images use. Unsigned, so nodes need
# `rebonogo stage --insecure-no-verify`.
set -euo pipefail
cd "$(dirname "$0")/../out"
mkdir -p www/os www/kubernetes
# Nodes only see what SHA256SUMS lists, so leftover files in www do no harm.
for kind in os kubernetes; do
    for d in "$kind"/*/; do
        case $d in os/4/ | os/5/) continue ;; esac
        [ -f "${d}SHA256SUMS" ] || continue
        ln -f "$d"*_* "www/$kind/"
        cat "${d}SHA256SUMS"
    done >"www/$kind/SHA256SUMS"
done
exec python3 -m http.server --bind 127.0.0.1 --directory www "${PORT:-8080}"
