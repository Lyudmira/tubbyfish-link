#!/usr/bin/env bash
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
pkg="$(cd "$here/.." && pwd)"
version="${VERSION:-1.0.0}"
out="$pkg/out"
mkdir -p "$out"

fixmodes() {
  find "$1" -type d -exec chmod 755 {} +
  find "$1" -type f -exec chmod 644 {} +
  find "$1" -type f \( -name tubbyfish-link -o -name rospo -o -name rg -o -name install.sh -o -name postinst -o -name prerm \) -exec chmod 755 {} +
}

for arch in amd64 arm64; do
  stage="$pkg/stage/linux-$arch"
  [[ -d "$stage" ]] || { echo "missing $stage (run packaging/stage.sh)"; exit 1; }

  tmp="$(mktemp -d)"
  mkdir -p "$tmp/tubbyfish-link"
  cp -a "$stage/." "$tmp/tubbyfish-link/"
  install -m 755 "$here/install.sh" "$tmp/tubbyfish-link/install.sh"
  fixmodes "$tmp/tubbyfish-link"
  tar -C "$tmp" --owner=0 --group=0 -czf "$out/tubbyfish-link-$version-linux-$arch.tar.gz" tubbyfish-link
  rm -rf "$tmp"

  root="$(mktemp -d)"
  mkdir -p "$root/DEBIAN" "$root/usr/lib/tubbyfish-link" "$root/usr/bin" "$root/usr/lib/systemd/user" "$root/usr/share/doc/tubbyfish-link"
  cp -a "$stage/." "$root/usr/lib/tubbyfish-link/"
  mv "$root/usr/lib/tubbyfish-link/licenses" "$root/usr/share/doc/tubbyfish-link/licenses"
  ln -s ../lib/tubbyfish-link/tubbyfish-link "$root/usr/bin/tubbyfish-link"
  cat > "$root/usr/lib/systemd/user/tubbyfish-link.service" <<'EOF'
[Unit]
Description=TubbyFish Link
After=network-online.target

[Service]
ExecStart=/usr/lib/tubbyfish-link/tubbyfish-link run
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
EOF
  size="$(du -sk "$root/usr" | cut -f1)"
  cat > "$root/DEBIAN/control" <<EOF
Package: tubbyfish-link
Version: $version
Architecture: $arch
Maintainer: TubbyFish <support@tubbyfish.com>
Installed-Size: $size
Section: net
Priority: optional
Homepage: https://tubbyfish.com
Description: TubbyFish Link
 Connects this computer's shell and files to TubbyFish.
 Bundles rospo (MIT) and ripgrep (MIT/Unlicense) unchanged.
EOF
  cat > "$root/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if [ "$1" = "configure" ] && command -v systemctl >/dev/null 2>&1; then
  systemctl --global enable tubbyfish-link.service >/dev/null 2>&1 || true
fi
exit 0
EOF
  cat > "$root/DEBIAN/prerm" <<'EOF'
#!/bin/sh
set -e
if [ "$1" = "remove" ] && command -v systemctl >/dev/null 2>&1; then
  systemctl --global disable tubbyfish-link.service >/dev/null 2>&1 || true
fi
exit 0
EOF
  fixmodes "$root"
  dpkg-deb --root-owner-group -Zxz --build "$root" "$out/tubbyfish-link_${version}_$arch.deb"
  rm -rf "$root"
done
ls -l "$out"
