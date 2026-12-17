"""Check `kubectl get nodes,pods -A -o json` on stdin, for kubernetes.sh.

usage: ready.py KUBELET_VERSION KUBELET_START BOOT_TIME (both in epoch seconds)

Prints the number of pods, or what is not ready yet with exit status 1.
"""

import datetime
import json
import sys

version, kubelet_start, boot = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])


def epoch(t):
    return datetime.datetime.fromisoformat(t.replace("Z", "+00:00")).timestamp()


try:
    items = json.load(sys.stdin)["items"]
except ValueError:
    sys.exit("no answer from the API server")

waiting, pods = [], 0
for item in items:
    name, status = item["metadata"]["name"], item["status"]
    ready = next((c for c in status.get("conditions", []) if c["type"] == "Ready"), {})
    ok = ready.get("status") == "True"
    if item["kind"] == "Node":
        ok = ok and status["nodeInfo"]["kubeletVersion"] == version
        ok = ok and epoch(ready["lastHeartbeatTime"]) >= kubelet_start
    else:
        pods += 1
        containers = status.get("containerStatuses", [])
        ok = ok and bool(containers)
        for c in containers:
            running = c["state"].get("running")
            # Allow for the boot time being rounded.
            ok = ok and c["ready"] and bool(running) and epoch(running["startedAt"]) >= boot - 1
    if not ok:
        waiting.append(name)

print(" ".join(waiting) if waiting or not pods else pods)
sys.exit(1 if waiting or not pods else 0)
