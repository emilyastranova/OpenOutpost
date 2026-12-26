#!/bin/sh
# Builds OpenOutpost. Needs only Go: every library is in vendor/, and nothing
# is downloaded.
#
#   ./build.sh             build for this machine
#   ./build.sh all         build for every platform into dist/
#   ./build.sh toolchains  build Go itself for other computers into toolchain/
#   ./build.sh kit         all of the above, plus source and checksums, so one
#                          outpost can start, repair or change others
#   ./build.sh release     programs, source and checksums, without Go itself
set -eu
cd "$(dirname "$0")"
export GOFLAGS=-mod=vendor GOTOOLCHAIN=local GOPROXY=off
exec go run ./tools/build "$@"
