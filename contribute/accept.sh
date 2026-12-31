#!/bin/sh
# Takes a pack that Claude wrote for a player, and that the player sent with
# the button in the lobby, from an issue into questions/, and thanks the player
# in the README. .github/workflows/claude.yml runs this.
# Usage: contribute/accept.sh NUMBER <text-of-the-issue
#
# The checksum shows whether the pack arrived whole. It cannot prove that
# Claude wrote it, so somebody has to check the pack before it is added.
set -eu
export LC_ALL=C
cd "$(dirname "$0")/.."
issue=${1:?which issue?}
fail() { echo "$*" >&2; exit 1; }
case $issue in *[!0-9]*) fail "The number of the issue, please." ;; esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# The pack is what stands in the first code block, up to its last line with text.
tr -d '\r' | awk '/^```/ {if (on) exit; on = 1; next} !on {next} /^[ \t]*$/ {gap = gap "\n"; next} {printf "%s", gap; gap = ""; print}' >"$tmp/pack"
grep -q '^# Written by Claude in Polymath ' "$tmp/pack" ||
	fail "This is not a pack that Claude wrote in the game. For others, please see CONTRIBUTING.md."
sum=$(sed -n 's/^# Checksum: //p' "$tmp/pack" | head -n 1)
[ "$sum" = "$(grep -v '^# Checksum: ' "$tmp/pack" | sha256sum | cut -d' ' -f1)" ] ||
	fail "The pack was changed or is not complete. Please paste it again as Polymath copied it."
category=$(sed -n 's/^# category: //p' "$tmp/pack" | head -n 1 | sed 's/ *([^()]*)$//')
slug=$(printf %s "$category" | tr '[:upper:]' '[:lower:]' | sed 's/[^a-z0-9][^a-z0-9]*/-/g; s/^-//; s/-$//' | cut -c1-40)
[ -n "$category" ] || fail "The category has no name."
name=$(sed -n 's/^# By: //p' "$tmp/pack" | head -n 1)
contact=$(sed -n 's/^# Contact: //p' "$tmp/pack" | head -n 1)
export name contact category
{
	printf '# category: %s (Claude)\n# Written by Claude for %s, and sent with issue %s\n' "$category" "$name" "$issue"
	# without the questions that the game has already
	for f in questions/*.txt; do sed -n 's/^Q: //p' "$f"; done | tr '[:upper:]' '[:lower:]' >"$tmp/have"
	HAVE=$tmp/have awk '
		BEGIN { RS = "\n"; while ((getline q < ENVIRON["HAVE"]) > 0) have[q] = 1; RS = ""; FS = "\n" }
		/^Q: / { q = tolower(substr($1, 4)); if (!(q in have)) print "\n" $0; have[q] = 1 }' "$tmp/pack"
} >"$tmp/new.txt"
n=$(grep -c '^Q: ' "$tmp/new.txt") || true
[ "$n" -ge 20 ] || fail "There are $n new questions in the pack, and it takes 20."
file=questions/claude-$slug-$issue.txt
go run . check "$tmp/new.txt" >&2
last=$(awk '/^### Credits/ {on = 1} on && /^## / {exit} on && /^- / {n = NR} END {print n + 0}' README.md)
[ "$last" -gt 0 ] || fail "The README has no credits."
# The credit goes under the others. Nothing in it is a command or a pattern here.
LAST=$last awk '
	function plain(s) { gsub(/[][<>*_`|\\]/, "", s); return s }
	NR != ENVIRON["LAST"] { print; next }
	{
		if ($0 !~ /The first name here could be yours/) print
		name = plain(ENVIRON["name"]); contact = plain(ENVIRON["contact"]); line = "- " name
		sub(/^(https?:\/\/)?(www\.)?github\.com\//, "@", contact); sub(/\/$/, "", contact)
		if (contact ~ /^@?[A-Za-z0-9-]+$/) { sub(/^@/, "", contact); line = "- [" name "](https://github.com/" contact ")" }
		else if (contact != "") line = line " (" contact ")"
		print line ", with Claude: " plain(ENVIRON["category"])
	}' README.md >"$tmp/readme"
cat "$tmp/new.txt" >"$file"
cat "$tmp/readme" >README.md
echo "$n questions on $category, by $name. Checksum $sum"
