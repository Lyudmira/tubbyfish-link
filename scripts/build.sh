#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="$(sed -n 's/^var Version = "\(.*\)"/\1/p' internal/buildinfo/buildinfo.go)"
LDFLAGS="-s -w -buildid="
FLAGS=(-trimpath -buildvcs=false)
only="${1:-all}"

build() {
  local os=$1 arch=$2 out=$3 extra=${4:-}
  echo "build $os/$arch -> $out"
  GOOS=$os GOARCH=$arch CGO_ENABLED=${CGO:-0} go build "${FLAGS[@]}" -ldflags "$LDFLAGS $extra" -o "$out" .
}

if [[ $only == all || $only == windows ]]; then
  build windows amd64 dist/windows-amd64/tubbyfish-link.exe "-H windowsgui"
  build windows arm64 dist/windows-arm64/tubbyfish-link.exe "-H windowsgui"
fi
if [[ $only == all || $only == linux ]]; then
  build linux amd64 dist/linux-amd64/tubbyfish-link
  build linux arm64 dist/linux-arm64/tubbyfish-link
fi
if [[ $only == all || $only == darwin ]]; then
  build darwin amd64 dist/darwin-amd64/tubbyfish-link
  build darwin arm64 dist/darwin-arm64/tubbyfish-link
fi
echo "version $VERSION"
