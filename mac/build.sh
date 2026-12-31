#!/bin/sh
# Builds dist/polymath-macos.dmg, for Apple silicon and Intel in one. Runs only
# on a Mac with Go and Apple's command line tools (xcode-select --install).
# Usage: mac/build.sh [version]
set -eu
cd "$(dirname "$0")/.."
v=${1:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
n=$(echo "${v#v}" | sed 's/[^0-9.].*//') # the Finder wants plain numbers
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
c=$t/dmg/Polymath.app/Contents
mkdir -p dist "$c/MacOS" "$c/Helpers" "$c/Resources"
for a in arm64:arm64 amd64:x86_64; do
	CGO_ENABLED=0 GOOS=darwin GOARCH=${a%:*} go build -trimpath -ldflags "-s -w -X main.version=${v#v}" -o "$t/go-${a#*:}" .
	xcrun swiftc -O -target "${a#*:}-apple-macos13.0" -o "$t/app-${a#*:}" mac/main.swift
done
lipo -create "$t/go-arm64" "$t/go-x86_64" -output "$c/Helpers/polymath"
lipo -create "$t/app-arm64" "$t/app-x86_64" -output "$c/MacOS/Polymath"
cp mac/polymath.icns "$c/Resources/"
for page in man/*; do
	mkdir -p "$c/Resources/man/man${page##*.}"
	cp "$page" "$c/Resources/man/man${page##*.}/"
done
cat >"$c/Info.plist" <<EOT
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
	<key>CFBundleIdentifier</key><string>io.github.doug445.polymath</string>
	<key>CFBundleName</key><string>Polymath</string>
	<key>CFBundleExecutable</key><string>Polymath</string>
	<key>CFBundleIconFile</key><string>polymath</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>${n:-0}</string>
	<key>CFBundleVersion</key><string>${n:-0}</string>
	<key>LSMinimumSystemVersion</key><string>13.0</string>
	<key>LSApplicationCategoryType</key><string>public.app-category.trivia-games</string>
	<key>NSHighResolutionCapable</key><true/>
	<key>NSLocalNetworkUsageDescription</key><string>To play with a friend on the same network.</string>
	<key>NSAppTransportSecurity</key><dict><key>NSAllowsArbitraryLoadsInWebContent</key><true/></dict>
</dict></plist>
EOT
# Without an Apple developer account there is no real signature, but Apple
# silicon refuses programs that have none at all.
codesign --force --sign - "$c/Helpers/polymath"
codesign --force --sign - "$t/dmg/Polymath.app"
codesign --verify --deep --strict "$t/dmg/Polymath.app"
ln -s /Applications "$t/dmg/Applications"
# On its own, hdiutil makes the disk too small for the app: "No space left on
# device". Compressed, the spare room takes next to nothing.
size=$(($(du -sm "$t/dmg" | cut -f1) * 5 / 4 + 20))
hdiutil create -ov -volname Polymath -srcfolder "$t/dmg" -size "${size}m" -format UDZO dist/polymath-macos.dmg
ls -l dist/polymath-macos.dmg
