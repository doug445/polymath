#!/bin/sh
# Packs what is in a folder into a .dmg.
# Usage: mac/dmg.sh folder file.dmg
set -eu
# On its own, hdiutil makes the disk too small for the app: "No space left on
# device". Compressed, the spare room takes next to nothing.
size=$(($(du -sm "$1" | cut -f1) * 5 / 4 + 20))
# "Resource busy" is macOS still looking at the app that was just copied.
for pause in 5 15 30 0; do
	hdiutil create -ov -volname Polymath -srcfolder "$1" -size "${size}m" -format UDZO "$2" && exit
	echo "No .dmg yet. Waiting $pause seconds."
	sleep $pause
done
exit 1
