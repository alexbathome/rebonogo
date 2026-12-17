#!/bin/bash
# Run end-to-end scenarios, two VMs at a time. Without arguments, run all.
# Needs OS versions 1-5 and both Kubernetes extensions: `make e2e-images`.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
logs=$here/../../out/e2e
mkdir -p "$logs"
[ $# -gt 0 ] || set -- update unhealthy panic kubernetes
printf '%s\n' "$@" | xargs -P "${JOBS:-2}" -I{} sh -c \
    '"$1/$2.sh" >"$3/$2.log" 2>&1; echo $? >"$3/$2.status"; tail -n 1 "$3/$2.log"' sh "$here" {} "$logs"
status=0
for t in "$@"; do
    if [ "$(cat "$logs/$t.status")" != 0 ]; then
        status=1
        echo "--- $t failed, from $logs/$t.log:"
        tail -n 25 "$logs/$t.log"
    fi
done
exit $status
