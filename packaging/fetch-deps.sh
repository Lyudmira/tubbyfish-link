#!/usr/bin/env bash
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
cache="$here/.cache"
mkdir -p "$cache"
filter="${1:-}"
sha() { if command -v sha256sum >/dev/null; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }

while read -r name url want; do
  [[ -z "$name" || "$name" == \#* || "$name" == *=* ]] && continue
  [[ -n "$filter" && "$name" != *"$filter"* ]] && continue
  out="$cache/$name"
  if [[ -f "$out" && ( "$want" == "-" || "$(sha "$out")" == "$want" ) ]]; then
    echo "ok (cached) $name"; continue
  fi
  echo "download $name"
  timeout 900 curl -fsSL --retry 3 --proto '=https' -o "$out.part" "$url"
  if [[ "$want" != "-" ]]; then
    got="$(sha "$out.part")"
    if [[ "$got" != "$want" ]]; then
      rm -f "$out.part"
      echo "SHA-256 mismatch for $name: got $got want $want" >&2
      exit 1
    fi
  fi
  mv "$out.part" "$out"
  echo "ok $name"
done < "$here/deps.env"
