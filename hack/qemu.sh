#!/bin/bash
# Boot a rebonogo image in QEMU.
#
#   hack/qemu.sh VERSION [extra qemu arguments]
#
# Environment: ARCH, VM (name; state lives in out/vm/$VM), SSH_PORT, MEM, CPUS (see below).
# The disk persists between runs; delete out/vm/$VM to start over.
# Connect with: ssh -F out/vm/$VM/ssh_config node
set -euo pipefail
repo=$(cd "$(dirname "$0")/.." && pwd)
version=$1
shift
host=$(uname -m)
[ "$host" = x86_64 ] && host=x86-64
[ "$host" = aarch64 ] && host=arm64
arch=${ARCH:-$host} vm=${VM:-dev} port=${SSH_PORT:-2222}
dir=$repo/out/vm/$vm
image=$repo/out/image/rebonogo_${version}_${arch}.raw
mkdir -p "$dir"

if [ ! -f "$image" ] || [ "$image.zst" -nt "$image" ]; then
    zstd -q -d -f "$image.zst" -o "$image.$$" && touch "$image.$$" && mv "$image.$$" "$image"
fi
if [ ! -f "$dir/disk.qcow2" ]; then
    # A full copy, so that rebuilding the image cannot damage existing VMs.
    qemu-img convert -f raw -O qcow2 "$image" "$dir/disk.qcow2.new"
    qemu-img resize -q "$dir/disk.qcow2.new" 16G
    mv "$dir/disk.qcow2.new" "$dir/disk.qcow2"
fi
[ -f "$dir/key" ] || ssh-keygen -q -t ed25519 -N '' -C rebonogo-dev -f "$dir/key"
cat >"$dir/ssh_config" <<CFG
Host node
  HostName 127.0.0.1
  Port $port
  User root
  IdentityFile $dir/key
  IdentitiesOnly yes
  IdentityAgent none
  StrictHostKeyChecking no
  UserKnownHostsFile /dev/null
  LogLevel ERROR
  ConnectTimeout 3
  ServerAliveInterval 2
  ServerAliveCountMax 3
CFG

fw=
for d in /opt/homebrew/share/qemu /usr/local/share/qemu /usr/share/qemu; do
    [ "$arch" = arm64 ] && f=$d/edk2-aarch64-code.fd || f=$d/edk2-x86_64-code.fd
    [ -f "$f" ] && fw=$f && break
done
[ -n "$fw" ] || { echo "no edk2 firmware found" >&2; exit 1; }
if [ "$arch" = arm64 ]; then
    qemu=(qemu-system-aarch64 -machine virt,gic-version=3)
else
    qemu=(qemu-system-x86_64 -machine q35)
fi
if [ "$arch" != "$host" ]; then
    qemu+=(-accel tcg -cpu max)
elif [ "$(uname)" = Darwin ]; then
    qemu+=(-accel hvf -cpu host)
else
    qemu+=(-accel kvm -cpu host)
fi
# QEMU on macOS cannot start a CPU again after stopping it, which kexec does: the
# machine returns with one CPU, after a 5 second wait. So start with just one.
[ "$(uname)" = Darwin ] && [ "$arch" = "$host" ] && CPUS=${CPUS:-1}
# UEFI variables persist, as they would on real hardware.
[ -f "$dir/vars.fd" ] || { head -c "$(wc -c <"$fw")" /dev/zero >"$dir/vars.fd"; }

exec "${qemu[@]}" -smp "${CPUS:-2}" -m "${MEM:-2048}" -nodefaults -display none \
    -drive "if=pflash,format=raw,readonly=on,file=$fw" \
    -drive "if=pflash,format=raw,file=$dir/vars.fd" \
    -drive "if=none,id=disk,format=qcow2,file=$dir/disk.qcow2,discard=unmap" \
    -device virtio-blk-pci,drive=disk,bootindex=1 \
    -netdev "user,id=net,hostfwd=tcp:127.0.0.1:$port-:22" -device virtio-net-pci,netdev=net \
    -device virtio-rng-pci \
    -smbios "type=11,value=io.systemd.credential.binary:ssh.authorized_keys.root=$(base64 <"$dir/key.pub" | tr -d '\n')" \
    -serial "${SERIAL:-mon:stdio}" "$@"
