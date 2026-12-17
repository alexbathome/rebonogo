#!/bin/bash
# A single node cluster from the Kubernetes extension, through an OS update and
# then a Kubernetes patch update that must not restart the machine.
VM=kubernetes
. "$(dirname "$0")/lib.sh"
old=1.37.3 new=1.37.4
export MEM=${MEM:-3072}

k() { node kubectl --kubeconfig /etc/kubernetes/admin.conf "$@"; }
# wait_ready KUBELET_VERSION: the node and every pod are up. After a restart the
# API first serves what it knew before, so only believe what is newer: the node
# status must come from the running kubelet, the containers from this boot.
wait_ready() {
    local deadline=$((SECONDS + 150)) since out=
    while [ $SECONDS -lt $deadline ]; do
        if since=$(node 'date -d "$(systemctl show kubelet -P ActiveEnterTimestamp)" +%s; grep btime /proc/stat | cut -d" " -f2') &&
            out=$(k get nodes,pods -A -o json 2>/dev/null | python3 "$repo/test/e2e/ready.py" "v$1" $since); then
            log "node and $out pods ready with v$1"
            return
        fi
        sleep 1
    done
    log "still waiting for: $out"
    node 'systemctl --failed --no-legend; journalctl -u kubelet -u containerd -n 30 -o cat --no-pager' || true
    fail "the cluster is not ready"
}

start_vm 1 -no-reboot
wait_status 1 good
serve

publish kubernetes $old
node rebonogo extension kubernetes
node systemctl start containerd
node 'mkdir -p /etc/cni/net.d && cat >/etc/cni/net.d/10-bridge.conflist' <"$repo/example/single-node/10-bridge.conflist"
node 'cat >/root/kubeadm.yaml' <"$repo/example/single-node/kubeadm.yaml"
node kubeadm init --config /root/kubeadm.yaml --ignore-preflight-errors=NumCPU >"$dir/kubeadm.log" 2>&1 || { tail -40 "$dir/kubeadm.log"; fail "kubeadm init"; }
wait_ready $old

publish os 2
stage
apply
wait_boot 2
wait_status 2 good
wait_ready $old

before=$(node 'crictl ps -q | sort | paste -sd,' 2>/dev/null)
publish kubernetes $new
node rebonogo extension kubernetes
wait_ready $new
assert_eq "boot ID" "$(node cat /proc/sys/kernel/random/boot_id)" "$boot_id"
assert_eq "running containers" "$(node 'crictl ps -q | sort | paste -sd,' 2>/dev/null)" "$before"
assert_eq "firmware boots" "$(firmware_boots)" 1
log PASS
