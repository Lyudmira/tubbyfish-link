#!/bin/sh
set -eu
src="$(cd "$(dirname "$0")" && pwd)"
dest="${XDG_DATA_HOME:-$HOME/.local/share}/tubbyfish-link"
if [ -x "$dest/tubbyfish-link" ]; then
  "$dest/tubbyfish-link" quit >/dev/null 2>&1 || true
  sleep 2
fi
mkdir -p "$dest" "$HOME/.local/bin"
cp -R "$src/tubbyfish-link" "$src/bin" "$src/licenses" "$dest/"
chmod 755 "$dest/tubbyfish-link" "$dest/bin/rospo" "$dest/bin/rg"
ln -sf "$dest/tubbyfish-link" "$HOME/.local/bin/tubbyfish-link"
"$dest/tubbyfish-link" autostart on
if command -v systemctl >/dev/null 2>&1 && systemctl --user show-environment >/dev/null 2>&1; then
  systemctl --user restart tubbyfish-link.service
else
  nohup "$dest/tubbyfish-link" run >/dev/null 2>&1 &
fi
echo "TubbyFish Link installed in $dest. A browser window opens for sign-in."
