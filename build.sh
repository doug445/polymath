#!/bin/sh
# Builds the Windows and Linux downloads into dist/, and adds the manual pages. Needs Go 1.27 or newer.
# The .dmg needs a Mac: see mac/build.sh.
# Usage: ./build.sh [version]
#
# rsrc_windows_amd64.syso puts the logo in the Windows program. To remake it:
#   go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --manifest none \
#     --icon docs/polymath.ico --product-name Polymath --file-description Polymath \
#     --original-filename polymath-windows.exe
set -eu
cd "$(dirname "$0")"
v=${1:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
# The website has the game too, for guests in a browser.
rm -rf docs/play
cp -r web docs/play
rm docs/play/start.*
rm -rf dist
mkdir dist
build() { # os arch file
	CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags "-s -w -X main.version=$v" -o "dist/$3" .
}
build windows amd64 polymath-windows.exe & a=$!
build linux amd64 polymath-linux-x64 & b=$!
build linux arm64 polymath-linux-arm64 & c=$!
wait $a
wait $b
wait $c

# The licenses of everything linked into the programs.
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' . | sort -u |
	while read -r path version dir; do
		printf '==== %s %s ====\n\n' "$path" "$version"
		found=
		for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING*; do
			[ -f "$f" ] && cat "$f" && found=1
		done
		[ "$found" ] || { echo "no license file for $path" >&2; exit 1; }
		echo
	done >dist/THIRD-PARTY-LICENSES.txt
cat >>dist/THIRD-PARTY-LICENSES.txt <<'EOT'
==== Questions in the (OTDB) categories ====

From Open Trivia DB, https://opentdb.com, by its contributors.
License: CC BY-SA 4.0, https://creativecommons.org/licenses/by-sa/4.0/
Changed: converted to Polymath's format; dated and duplicate questions left out.

==== Questions in the (OTQA) categories ====

From OpenTriviaQA, https://github.com/uberspot/OpenTriviaQA, by its contributors.
License: CC BY-SA 4.0, https://creativecommons.org/licenses/by-sa/4.0/
Changed: converted to Polymath's format, some apostrophes restored, and only part of the questions kept.
EOT
cp man/* dist/
(cd dist && sha256sum -- * >SHA256SUMS)
ls -l dist
