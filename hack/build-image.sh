#!/bin/bash
# Build one OS version. Runs on Linux; `make image` calls it, through the
# builder VM when on macOS.
#
#   hack/build-image.sh VERSION ARCH UPDATE_URL [PROFILE...]
#
# Results: out/image/  bootable disk image
#          out/os/VERSION/  files to publish for systemd-sysupdate
set -euo pipefail
version=$1 arch=$2 url=$3
shift 3
repo=$(cd "$(dirname "$0")/.." && pwd)
name=rebonogo_${version}_${arch}
# mkosi wants a real Linux file system, not the folder shared with macOS.
work=${XDG_CACHE_HOME:-$HOME/.cache}/rebonogo
mkdir -p "$work"/{cache,packages,output,build}

args=(--directory "$repo/image" --force
    --image-version "$version" --architecture "$arch"
    --output-directory "$work/output" --cache-directory "$work/cache"
    --package-cache-directory "$work/packages"
    --environment "UPDATE_URL=$url"
    --extra-tree "$repo/out/bin/$arch/rebonogo:/usr/bin/rebonogo")
for p in "$@"; do args+=(--profile "$p"); done
mkosi "${args[@]}" build

dest=$repo/out/os/$version
rm -rf "$dest.tmp" "$dest"
mkdir -p "$dest.tmp" "$repo/out/image"
for f in "$work/output/$name".usr-*.raw; do
    zstd -q -T0 -3 -f "$f" -o "$dest.tmp/$(basename "$f").zst"
done
cp "$work/output/$name.efi" "$dest.tmp/"
(cd "$dest.tmp" && sha256sum -- * >SHA256SUMS)
mv "$dest.tmp" "$dest"
zstd -q -T0 -3 -f "$work/output/$name.raw" -o "$repo/out/image/$name.raw.zst"
rm -f "$work/output/$name"*
ls -lh "$dest"
