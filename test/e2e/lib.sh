# Helpers for the end-to-end tests. Each scenario runs in its own VM, named by
# $VM, with its own disk, SSH port and update server directory.
# shellcheck shell=bash
set -euo pipefail
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
host=$(uname -m)
[ "$host" = x86_64 ] && host=x86-64
[ "$host" = aarch64 ] && host=arm64
export ARCH=${ARCH:-$host} VM
server_pid= qemu_pid=

log() { printf '%s [%s] %s\n' "$(date +%T)" "$VM" "$*"; }
fail() {
    log "FAIL: $*" >&2
    log "serial log: $dir/serial.log" >&2
    exit 1
}
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])'; }
node() { ssh -F "$dir/ssh_config" node "$@"; }
vm_alive() { kill -0 "$qemu_pid" 2>/dev/null; }

cleanup() {
    [ -z "$server_pid" ] || kill "$server_pid" 2>/dev/null || true
    if [ -n "$qemu_pid" ] && [ -z "${KEEP:-}" ]; then kill "$qemu_pid" 2>/dev/null || true; fi
}

# start_vm VERSION [qemu arguments]: boot a fresh disk and wait for SSH.
start_vm() {
    local version=$1
    shift
    dir=$repo/out/vm/$VM
    if [ -f "$dir/pid" ] && kill -0 "$(cat "$dir/pid")" 2>/dev/null; then
        fail "a VM is already running, pid $(cat "$dir/pid")"
    fi
    rm -rf "$dir"
    mkdir -p "$dir/www"
    trap cleanup EXIT
    SSH_PORT=$(free_port)
    export SSH_PORT
    SERIAL=file:$dir/serial.log "${QEMU:-$repo/hack/qemu.sh}" "$version" -pidfile "$dir/pid" "$@" \
        >"$dir/qemu.log" 2>&1 &
    qemu_pid=$!
    boot_id=none
    wait_boot "$version"
}

# wait_boot VERSION [SECONDS]: wait for a new boot of VERSION. Gives up early
# when the VM is gone or stuck.
wait_boot() {
    local want=$1 deadline=$((SECONDS + ${2:-60})) out id v
    while [ $SECONDS -lt $deadline ]; do
        if ! vm_alive; then fail "the VM exited, by a firmware reset or a crash: $(tail -n 2 "$dir/qemu.log")"; fi
        if grep -aq 'You are in emergency mode' "$dir/serial.log" 2>/dev/null; then fail "emergency mode"; fi
        if [ -f "$dir/ssh_config" ] && out=$(node 'cat /proc/sys/kernel/random/boot_id; . /usr/lib/os-release; echo $IMAGE_VERSION' 2>/dev/null); then
            id=$(sed -n 1p <<<"$out") v=$(sed -n 2p <<<"$out")
            if [ -n "$v" ] && [ "$id" != "$boot_id" ]; then
                if [ "$v" = "$want" ]; then
                    boot_id=$id
                    log "version $v is up"
                    return
                fi
                # Passing through another version is fine, e.g. during rollback.
            fi
        fi
        sleep 0.5
    done
    fail "version $want did not come up"
}

# wait_status VERSION STATUS: wait until the agent reports this state.
wait_status() {
    local deadline=$((SECONDS + 40))
    until node rebonogo status 2>/dev/null | grep -Eq "^[* ] $1[[:space:]]+$2\$"; do
        if [ $SECONDS -ge $deadline ]; then
            node 'rebonogo status; systemctl --failed --no-legend; systemctl list-jobs --no-legend; journalctl -u rebonogo-health -o cat --no-pager' || true
            fail "version $1 is not '$2'"
        fi
        sleep 0.5
    done
}

# Counted from the outside, on the serial console: systemd's KExecCount needs
# kernel live update support, and its firmware times are stale after a kexec.
firmware_boots() { grep -ac '^UEFI firmware' "$dir/serial.log" || true; }
kexecs() { grep -ac 'kexec_core: Starting new kernel' "$dir/serial.log" || true; }
assert_eq() { [ "$2" = "$3" ] || fail "$1: got '$2', want '$3'"; }

# serve: start this VM's update server and point the node at it.
serve() {
    local port
    port=$(free_port)
    mkdir -p "$dir/www/os" "$dir/www/kubernetes"
    python3 -m http.server --bind 127.0.0.1 --directory "$dir/www" "$port" >"$dir/www.log" 2>&1 &
    server_pid=$!
    # Files in /etc override those of the same name in /usr/lib.
    node "for d in sysupdate.d sysupdate.kubernetes.d; do
        mkdir -p /etc/\$d
        for f in /usr/lib/\$d/*.transfer; do
            sed 's|^Path=http.*/\\([a-z]*\\)/\$|Path=http://10.0.2.2:$port/\\1/|' \$f >/etc/\$d/\${f##*/}
        done
    done
    export GNUPGHOME=/root/e2e-key
    mkdir -m 700 \$GNUPGHOME
    gpg --batch --quiet --passphrase '' --quick-gen-key e2e default default never 2>/dev/null
    gpg --export e2e >/etc/systemd/import-pubring.pgp"
}

# publish os|kubernetes VERSION: offer a version on this VM's update server,
# signed with the throwaway key that `serve` made the node trust.
publish() {
    ln -f "$repo/out/$1/$2"/*_* "$dir/www/$1/"
    cat "$repo/out/$1/$2/SHA256SUMS" >>"$dir/www/$1/SHA256SUMS"
    node 'GNUPGHOME=/root/e2e-key gpg --batch --quiet --armor --detach-sign' \
        <"$dir/www/$1/SHA256SUMS" >"$dir/www/$1/SHA256SUMS.asc"
}
stage() {
    local out
    out=$(node rebonogo stage 2>&1) || fail "stage: $out"
}
# apply [VERSION]: switch versions. SSH may drop while the node goes down.
apply() {
    local rc=0
    node rebonogo apply "$@" || rc=$?
    [ $rc = 0 ] || [ $rc = 255 ] || fail "apply exited with $rc"
}
