#!/bin/sh
# Installs or updates Polymath on Linux, for the current user, without root:
#   curl -fsSL https://raw.githubusercontent.com/doug445/polymath/main/install.sh | sh
# It picks the right download for this computer, checks it, and adds Polymath to
# the applications menu. Stats, friends and questions in ~/.config/polymath stay.
# shellcheck disable=SC2016 # $HOME in the PATH line is for the shell to fill in later
set -eu

fail() {
	echo "polymath: $*" >&2
	exit 1
}

fetch() { # url file
	if command -v curl >/dev/null; then
		curl -fsSL --retry 3 -o "$2" "$1"
	elif command -v wget >/dev/null; then
		wget -q -O "$2" "$1"
	else
		fail "please install curl or wget first"
	fi
}

main() {
	repo=https://github.com/doug445/polymath
	case $(uname -s) in
	Linux) ;;
	Darwin) fail "on a Mac, use polymath-macos.dmg from $repo/releases/latest" ;;
	*) fail "this script is only for Linux. See $repo/releases/latest" ;;
	esac
	case $(uname -m) in
	x86_64 | amd64) file=polymath-linux-x64 ;;
	aarch64 | arm64) file=polymath-linux-arm64 ;;
	*) fail "there is no download for $(uname -m), only for 64-bit x86 and ARM" ;;
	esac

	bin=$HOME/.local/bin
	data=${XDG_DATA_HOME:-$HOME/.local/share}
	mkdir -p "$bin" "$data/applications" "$data/icons/hicolor/scalable/apps"
	tmp=$(mktemp -d "$bin/.polymath-XXXXXX") # next to the target, so that the last step is a rename
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' HUP INT TERM

	echo "Downloading $file..."
	fetch "$repo/releases/latest/download/$file" "$tmp/$file" || fail "the download failed"
	fetch "$repo/releases/latest/download/SHA256SUMS" "$tmp/SHA256SUMS" || fail "the download failed"
	(cd "$tmp" && grep " [ *]\{0,1\}$file\$" SHA256SUMS | sha256sum -c - >/dev/null 2>&1) ||
		fail "the download was damaged. Please try again"
	chmod 755 "$tmp/$file"
	version=$("$tmp/$file" -version) || fail "the program does not run on this computer"
	mv -f "$tmp/$file" "$bin/polymath"

	# man looks here because of ~/.local/bin in the PATH.
	for page in polymath.6 polymath-questions.5; do
		grep " [ *]\{0,1\}$page\$" "$tmp/SHA256SUMS" >"$tmp/sum" || continue # 2.2.0 and older had none
		dir=$HOME/.local/share/man/man${page##*.}
		if fetch "$repo/releases/latest/download/$page" "$tmp/$page" && (cd "$tmp" && sha256sum -c sum >/dev/null 2>&1); then
			mkdir -p "$dir"
			chmod 644 "$tmp/$page"
			mv -f "$tmp/$page" "$dir/$page"
		else
			echo "Could not get the manual page $page. Everything else works."
		fi
	done

	fetch https://raw.githubusercontent.com/doug445/polymath/main/web/icon.svg "$tmp/icon.svg" &&
		mv -f "$tmp/icon.svg" "$data/icons/hicolor/scalable/apps/polymath.svg" ||
		echo "Could not get the icon. Everything else works."
	cat >"$data/applications/polymath.desktop" <<EOT
[Desktop Entry]
Type=Application
Name=Polymath
Comment=Trivia for up to eight, or for you alone
Exec="$bin/polymath"
Icon=polymath
Terminal=true
Categories=Game;
Keywords=trivia;quiz;
EOT

	echo "Installed $version in $bin"
	echo "Start it from the applications menu, or type: polymath"
	[ ! -e "$HOME/.local/share/man/man6/polymath.6" ] || echo "The manual: man polymath"
	case ":$PATH:" in
	*":$bin:"*) return ;;
	esac
	line='export PATH="$HOME/.local/bin:$PATH"'
	case ${SHELL##*/} in
	bash) rc=$HOME/.bashrc ;;
	zsh) rc=${ZDOTDIR:-$HOME}/.zshrc ;;
	fish)
		rc=${XDG_CONFIG_HOME:-$HOME/.config}/fish/config.fish
		line='fish_add_path "$HOME/.local/bin"'
		mkdir -p "${rc%/*}"
		;;
	*) rc=$HOME/.profile ;;
	esac
	grep -qxF "$line" "$rc" 2>/dev/null || printf '\n%s\n' "$line" >>"$rc"
	echo "To make that command work, $bin was added to your PATH in $rc. Open a new terminal first."
}

main
