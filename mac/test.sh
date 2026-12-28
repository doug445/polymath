#!/bin/sh
# Installs dist/polymath-macos.dmg the way a player does, and checks that the
# window opens, the game runs in it, and nothing is left when the app ends.
# Meant for a test machine: it replaces Polymath in /Applications.
set -eu
cd "$(dirname "$0")/.."
fail() { echo "FAIL: $*"; exit 1; }
within() { # seconds command...
	n=$1; shift
	while ! "$@" >/dev/null 2>&1; do n=$((n - 1)); [ $n -gt 0 ] || return 1; sleep 1; done
}
hdiutil attach -nobrowse -mountpoint /tmp/polymath-dmg dist/polymath-macos.dmg
[ -L /tmp/polymath-dmg/Applications ] || fail "no Applications folder to drag to"
rm -rf /Applications/Polymath.app
cp -R /tmp/polymath-dmg/Polymath.app /Applications/
hdiutil detach -quiet /tmp/polymath-dmg
codesign --verify --deep --strict /Applications/Polymath.app
helper=/Applications/Polymath.app/Contents/Helpers/polymath
for f in "$helper" /Applications/Polymath.app/Contents/MacOS/Polymath; do
	lipo "$f" -verify_arch arm64 x86_64 || fail "$f is not for both kinds of Mac"
done
"$helper" -version

# With a saved name, "solo" goes straight to the table, and the page connects.
data="$HOME/Library/Application Support/polymath"
mkdir -p "$data"
[ -f "$data/me.json" ] || echo '{"name":"Ann"}' >"$data/me.json"
open /Applications/Polymath.app --args solo
within 20 pgrep -f "$helper" || fail "the app did not start the game"
pid=$(pgrep -f "$helper")
connected() { lsof -nP -a -p "$pid" -iTCP -sTCP:ESTABLISHED | grep -q 127.0.0.1; }
within 40 connected || fail "the page did not open in the window"
sleep 5
connected || fail "the page lost the game"
screencapture -x dist/mac-window.png || true
pkill -9 -x Polymath # the worst case: a crash
gone() { ! pgrep -f "$helper"; }
within 10 gone || fail "the game still runs after the app is gone"
echo "Installed from the .dmg, window opened, game connected, nothing left behind."
