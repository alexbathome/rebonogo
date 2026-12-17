#!/bin/bash
# Build the Kubernetes system extension from pinned upstream static binaries.
# Runs on Linux; `make sysext` calls it.
#
#   sysext/kubernetes/build.sh KUBERNETES_VERSION ARCH
#
# Result: out/kubernetes/VERSION/kubernetes_VERSION_ARCH.raw
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
version=$1 arch=$2
case $arch in
arm64) goarch=arm64 ;;
x86-64) goarch=amd64 ;;
*) echo "unsupported architecture: $arch" >&2; exit 1 ;;
esac
# shellcheck source=versions.env
. "$here/versions.env"

cache=${XDG_CACHE_HOME:-$HOME/.cache}/rebonogo/downloads
mkdir -p "$cache"
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT

# fetch URL: download once, and only accept files listed in checksums.txt.
fetch() {
    local url=$1 sum file
    sum=$(awk -v u="$url" '$2 == u { print $1 }' "$here/checksums.txt")
    [ -n "$sum" ] || { echo "no checksum pinned for $url" >&2; exit 1; }
    file=$cache/$sum
    if [ ! -f "$file" ]; then
        curl -fsSL --retry 3 -o "$file.tmp" "$url"
        echo "$sum  $file.tmp" | sha256sum --check --quiet
        mv "$file.tmp" "$file"
    fi
    echo "$file"
}

bin=$root/usr/bin
mkdir -p "$bin" "$root/usr/libexec/cni" "$root/usr/lib/extension-release.d"

gh=https://github.com
for b in kubelet kubeadm kubectl; do
    f=$(fetch "https://dl.k8s.io/release/v$version/bin/linux/$goarch/$b")
    install -m 0755 "$f" "$bin/$b"
done
f=$(fetch "$gh/containerd/containerd/releases/download/v$CONTAINERD/containerd-static-$CONTAINERD-linux-$goarch.tar.gz")
tar -xzf "$f" -C "$root/usr" --no-same-owner bin/containerd bin/containerd-shim-runc-v2 bin/ctr
f=$(fetch "$gh/opencontainers/runc/releases/download/v$RUNC/runc.$goarch")
install -m 0755 "$f" "$bin/runc"
f=$(fetch "$gh/kubernetes-sigs/cri-tools/releases/download/v$CRICTL/crictl-v$CRICTL-linux-$goarch.tar.gz")
tar -xzf "$f" -C "$bin" --no-same-owner crictl
f=$(fetch "$gh/containernetworking/plugins/releases/download/v$CNI/cni-plugins-linux-$goarch-v$CNI.tgz")
tar -xzf "$f" -C "$root/usr/libexec/cni" --no-same-owner

cp -R "$here/tree/." "$root/"
cat >"$root/usr/lib/extension-release.d/extension-release.kubernetes" <<REL
ID=rebonogo
SYSEXT_LEVEL=1
ARCHITECTURE=$arch
EXTENSION_RELOAD_MANAGER=1
REL
# The image is called kubernetes_VERSION_ARCH.raw, which the strict name check
# does not match with the file above.
setfattr -n user.extension-release.strict -v 0 \
    "$root/usr/lib/extension-release.d/extension-release.kubernetes"
chmod -R u=rwX,go=rX "$root"

dest=$repo/out/kubernetes/$version
out=kubernetes_${version}_${arch}.raw
mkdir -p "$dest"
rm -f "$dest"/*
# shellcheck disable=SC2086
mkfs.erofs -zzstd --all-root --quiet "$cache/$out.tmp" "$root"
mv "$cache/$out.tmp" "$dest/$out"
(cd "$dest" && sha256sum -- *.raw >SHA256SUMS)
ls -lh "$dest"
