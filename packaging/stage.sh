#!/usr/bin/env bash
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/.." && pwd)"
cache="$here/.cache"
. <(grep -E '^[A-Z_]+=' "$here/deps.env")
targets=("${@:-windows-amd64 linux-amd64 linux-arm64 darwin-amd64 darwin-arm64}")
read -r -a targets <<< "${targets[*]}"

rg_asset() {
  case $1 in
    windows-amd64) echo "ripgrep-$RG_VERSION-x86_64-pc-windows-msvc.zip" ;;
    linux-amd64)   echo "ripgrep-$RG_VERSION-x86_64-unknown-linux-musl.tar.gz" ;;
    linux-arm64)   echo "ripgrep-$RG_VERSION-aarch64-unknown-linux-gnu.tar.gz" ;;
    darwin-amd64)  echo "ripgrep-$RG_VERSION-x86_64-apple-darwin.tar.gz" ;;
    darwin-arm64)  echo "ripgrep-$RG_VERSION-aarch64-apple-darwin.tar.gz" ;;
  esac
}

for t in "${targets[@]}"; do
  os=${t%-*}
  ext=""; [[ $os == windows ]] && ext=".exe"
  out="$here/stage/$t"
  echo "stage $t"
  rm -rf "$out"
  mkdir -p "$out/bin" "$out/licenses"
  cp "$root/dist/$t/tubbyfish-link$ext" "$out/"
  cp "$cache/rospo-$t$ext" "$out/bin/rospo$ext"
  cp "$cache/rospo-LICENSE" "$out/licenses/rospo-LICENSE.txt"
  tmp="$(mktemp -d)"
  a="$(rg_asset "$t")"
  if [[ $a == *.zip ]]; then unzip -q "$cache/$a" -d "$tmp"; else tar -xzf "$cache/$a" -C "$tmp"; fi
  d="$(find "$tmp" -maxdepth 1 -mindepth 1 -type d | head -1)"
  cp "$d/rg$ext" "$out/bin/"
  for f in COPYING LICENSE-MIT UNLICENSE; do [[ -f "$d/$f" ]] && cp "$d/$f" "$out/licenses/ripgrep-$f.txt"; done
  rm -rf "$tmp"
  if [[ $os == windows ]]; then
    7z x -y -bso0 -bsp0 -o"$out/git" "$cache/PortableGit-$GIT_VERSION-64-bit.7z.exe"
    cp "$out/git/LICENSE.txt" "$out/licenses/git-for-windows-LICENSE.txt" 2>/dev/null || true
  fi
  [[ $os != windows ]] && chmod 755 "$out/tubbyfish-link" "$out/bin/rospo" "$out/bin/rg"
  cat > "$out/licenses/THIRD-PARTY.txt" <<EOF
TubbyFish Link ships these programs unchanged:
- rospo $ROSPO_VERSION (MIT License), https://github.com/ferama/rospo
- ripgrep $RG_VERSION (MIT or Unlicense), https://github.com/BurntSushi/ripgrep
EOF
  [[ $os == windows ]] && echo "- Git for Windows $GIT_VERSION, PortableGit (GPLv2 and others, see git/LICENSE.txt), https://gitforwindows.org" >> "$out/licenses/THIRD-PARTY.txt"
  echo "  $(du -sh "$out" | cut -f1)"
done
