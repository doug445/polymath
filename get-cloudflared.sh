#!/bin/sh
# Installs Cloudflare's tunnel helper into ~/.local/bin, for hosting over the
# internet. Checks the download against the digest that GitHub publishes.
set -eu
case $(uname -m) in
x86_64) file=cloudflared-linux-amd64 ;;
aarch64) file=cloudflared-linux-arm64 ;;
*) echo "No build for $(uname -m). See https://github.com/cloudflare/cloudflared/releases" >&2; exit 1 ;;
esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL https://api.github.com/repos/cloudflare/cloudflared/releases/latest -o "$tmp/release.json"
python3 -I - "$tmp/release.json" "$file" >"$tmp/asset" <<'PY'
import json, sys
for a in json.load(open(sys.argv[1]))["assets"]:
    if a["name"] == sys.argv[2] and a["digest"].startswith("sha256:"):
        print(a["digest"][7:], a["browser_download_url"])
PY
read -r sum url <"$tmp/asset"
echo "Downloading $url"
curl -fsSL "$url" -o "$tmp/cloudflared"
echo "$sum  $tmp/cloudflared" | sha256sum -c --quiet
mkdir -p "$HOME/.local/bin"
install -m 755 "$tmp/cloudflared" "$HOME/.local/bin/cloudflared"
echo "Installed $HOME/.local/bin/cloudflared"
