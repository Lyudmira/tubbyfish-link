#!/usr/bin/env bash
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
pkg="$(cd "$here/.." && pwd)"
version="${VERSION:-1.0.0}"
out="$pkg/out"
work="$(mktemp -d)"
app="$work/root/Applications/TubbyFish Link.app"
mkdir -p "$app/Contents/MacOS/bin" "$app/Contents/Resources" "$out" "$work/scripts"

a="$pkg/stage/darwin-amd64"; b="$pkg/stage/darwin-arm64"
lipo -create -output "$app/Contents/MacOS/tubbyfish-link" "$a/tubbyfish-link" "$b/tubbyfish-link"
lipo -create -output "$app/Contents/MacOS/bin/rospo" "$a/bin/rospo" "$b/bin/rospo"
lipo -create -output "$app/Contents/MacOS/bin/rg" "$a/bin/rg" "$b/bin/rg"
cp -R "$a/licenses" "$app/Contents/Resources/licenses"
chmod 755 "$app/Contents/MacOS/tubbyfish-link" "$app/Contents/MacOS/bin/"*

cat > "$app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleIdentifier</key><string>fish.tubby.link</string>
  <key>CFBundleName</key><string>TubbyFish Link</string>
  <key>CFBundleExecutable</key><string>tubbyfish-link</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$version</string>
  <key>CFBundleVersion</key><string>$version</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>LSUIElement</key><true/>
</dict>
</plist>
EOF

cat > "$work/scripts/postinstall" <<'EOF'
#!/bin/sh
exe="$2/Applications/TubbyFish Link.app/Contents/MacOS/tubbyfish-link"
"$exe" quit >/dev/null 2>&1 || true
"$exe" autostart on || true
exit 0
EOF
chmod 755 "$work/scripts/postinstall"

pkgbuild --root "$work/root" --identifier fish.tubby.link --version "$version" \
  --install-location "/" --scripts "$work/scripts" "$work/link.pkg"

cat > "$work/distribution.xml" <<EOF
<?xml version="1.0" encoding="utf-8"?>
<installer-gui-script minSpecVersion="2">
  <title>TubbyFish Link</title>
  <domains enable_anywhere="false" enable_currentUserHome="true" enable_localSystem="false"/>
  <options customize="never" require-scripts="false" hostArchitectures="x86_64,arm64"/>
  <choices-outline><line choice="default"/></choices-outline>
  <choice id="default" title="TubbyFish Link"><pkg-ref id="fish.tubby.link"/></choice>
  <pkg-ref id="fish.tubby.link" version="$version">link.pkg</pkg-ref>
</installer-gui-script>
EOF
productbuild --distribution "$work/distribution.xml" --package-path "$work" "$out/TubbyFish-Link-$version.pkg"
rm -rf "$work"
echo "built $out/TubbyFish-Link-$version.pkg"
