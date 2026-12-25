#!/bin/sh
# Builds OpenOutpost. Needs only Go: every library is in vendor/, and nothing
# is downloaded.
#
#   ./build.sh           build for this machine
#   ./build.sh all       build for every platform into dist/
#   ./build.sh kit       the above, plus source and checksums, so one outpost
#                        can start or rebuild others with no Internet
#
# Go archives placed in toolchain/ are copied into the kit too.
set -eu
cd "$(dirname "$0")"
export GOFLAGS=-mod=vendor GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0
version=${VERSION:-0.1.0}
flags="-s -w -X main.version=$version"

if [ "${1:-}" = "" ]; then
  exec go build -trimpath -ldflags "$flags" -o . ./cmd/openoutpost
fi
[ "$1" = all ] || [ "$1" = kit ] || { echo "usage: ./build.sh [all|kit]" >&2; exit 2; }

rm -rf dist && mkdir dist
for t in linux/amd64 linux/386 linux/arm64 linux/arm linux/riscv64 linux/mipsle linux/ppc64le \
         windows/amd64 windows/386 windows/arm64 darwin/amd64 darwin/arm64 \
         freebsd/amd64 freebsd/arm64 openbsd/amd64; do
  os=${t%/*} arch=${t#*/} ext=
  [ "$os" = windows ] && ext=.exe
  echo "building $t"
  # GOARM=6 covers the first Raspberry Pi, softfloat covers cheap routers.
  GOOS=$os GOARCH=$arch GOARM=6 GOMIPS=softfloat GO386=softfloat \
    go build -trimpath -ldflags "$flags" -o "dist/openoutpost-$version-$os-$arch$ext" ./cmd/openoutpost
done
# The programs contain these libraries and Go itself, whose licenses ask that
# their notices go along with every copy.
{
  cat LICENSE
  find vendor -type f \( -iname 'LICENSE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' -o -iname 'PATENTS*' \) | LC_ALL=C sort |
    while read -r f; do printf '\n\n===== %s =====\n\n' "$f"; cat "$f"; done
  if [ -f "$(go env GOROOT)/LICENSE" ]; then printf '\n\n===== Go =====\n\n'; cat "$(go env GOROOT)/LICENSE"; fi
} > dist/LICENSES.txt
if [ "$1" = kit ]; then
  tar --exclude=./dist --exclude=./data --exclude=./toolchain --exclude=./.git --exclude=./openoutpost \
    --exclude=./openoutpost.exe -czf "${TMPDIR:-/tmp}/oo-source.$$" .
  mv "${TMPDIR:-/tmp}/oo-source.$$" "dist/openoutpost-$version-source.tar.gz"
  for f in toolchain/*; do if [ -f "$f" ]; then cp "$f" dist/; fi; done
fi
(cd dist && sha256sum -- * > ../SHA256SUMS.tmp && mv ../SHA256SUMS.tmp SHA256SUMS)
ls -lh dist
