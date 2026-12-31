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

# The command and the manual, set up with the lines from the README.
# shellcheck disable=SC2016
sed -n '/^sudo mkdir -p \/usr\/local\/bin/,/^```$/{/^```$/d;p;}' README.md >/tmp/polymath-terminal.sh
[ "$(wc -l </tmp/polymath-terminal.sh)" -ge 4 ] || fail "the README does not say how to use the terminal"
sh -e /tmp/polymath-terminal.sh
[ "$(/usr/local/bin/polymath -version)" = "$("$helper" -version)" ] || fail "polymath does not work as a command"
# shellcheck disable=SC2086 # section and name
for page in "6 polymath" "5 polymath-questions"; do
	MANPAGER="cat" man $page | col -b >/tmp/polymath-page.txt || fail "no manual page $page"
	grep -q "SEE ALSO" /tmp/polymath-page.txt || fail "the manual page $page is not complete"
done
mandoc -T lint -W warning man/* || fail "mandoc complains about the manual pages"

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

# An old version updates itself. The new one comes from a stand-in for GitHub.
shop=$(mktemp -d)
app=/Applications/Polymath.app
for v in 9.9.9 1.2.3; do # the installed app is the old one in the end
	rm "$helper" # go build does not replace a program for two kinds of Mac
	CGO_ENABLED=0 go build -ldflags "-X main.version=$v" -o "$helper" .
	codesign --force --sign - "$helper"
	codesign --force --sign - "$app"
	[ $v = 1.2.3 ] || ditto "$app" "$shop/dmg/Polymath.app"
done
pack() { hdiutil create -ov -volname Polymath -srcfolder "$shop/dmg" -format UDZO "$shop/app.dmg"; }
pack || { sleep 10; pack; } || { sleep 20; pack; } || fail "could not make the new version's .dmg"
cat >"$shop/shop.py" <<'EOT'
import hashlib, http.server, sys
dmg = open(sys.argv[1], "rb").read()
class Shop(http.server.BaseHTTPRequestHandler):
    def do_HEAD(self): self.do_GET()
    def do_GET(self):
        body = dmg if self.path.endswith(".dmg") else (hashlib.sha256(dmg).hexdigest() + "  polymath-macos.dmg\n").encode()
        self.send_response(302 if self.path == "/latest" else 200)
        if self.path == "/latest": self.send_header("Location", "/tag/v9.9.9")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if self.command == "GET": self.wfile.write(body)
http.server.HTTPServer(("127.0.0.1", 8123), Shop).serve_forever()
EOT
python3 "$shop/shop.py" "$shop/app.dmg" 2>"$shop/log" &
trap 'kill $! 2>/dev/null; pkill -9 -x Polymath || true' EXIT
within 20 curl -fs http://127.0.0.1:8123/SHA256SUMS || fail "no stand-in for GitHub"
open --env POLYMATH_RELEASES=http://127.0.0.1:8123 --env "POLYMATH_RESUME=8124 test 0" "$app"
offered() { curl -fs http://127.0.0.1:8124/test/online | grep -q '"newer":true'; }
within 30 offered || fail "the start screen offers no update"
old=$(pgrep -f "$helper")
curl -fs -X POST http://127.0.0.1:8124/test/update
replaced() { [ "$("$helper" -version)" = "polymath 9.9.9" ]; }
within 60 replaced || fail "not updated: $(curl -s http://127.0.0.1:8124/test/online)"
back() { pid=$(pgrep -f "$helper") && [ "$pid" != "$old" ] && connected; }
within 40 back || fail "the new version did not open"
codesign --verify --deep --strict "$app"
[ -z "$(find /Applications -maxdepth 1 -name '.polymath-update-*')" ] || fail "the update left its folder behind"
echo "Updated itself, and opened again."
