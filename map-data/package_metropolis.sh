#!/bin/sh
# Deterministic transport of a verified, prebuilt city pack. No raw tarball
# is left in the repository; Docker reconstructs and verifies it at build time.
set -eu
city=${1:?city msk, bangkok or nyc}
parent=${2:?directory containing city.pack}
out=${3:?destination directory}
case "$city" in msk|bangkok|nyc) ;; *) exit 2;; esac
test -f "$parent/$city.pack/manifest.json"
mkdir -p "$out"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
archive="$city.pack.tar.gz"
# GNU tar/gzip, run on the offline data builder, not on Railway.
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -C "$parent" -cf - "$city.pack" | gzip -n > "$tmp/$archive"
(cd "$tmp" && sha256sum "$archive") > "$out/$archive.sha256"
rm -f "$out/$archive".part*
split -b 1048576 -d -a 3 "$tmp/$archive" "$out/$archive.part"
