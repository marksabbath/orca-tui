#!/bin/sh
# Writes the license texts of everything the release binary embeds: the Go
# standard library and every module the build links for the release
# platforms. Run by .goreleaser.yaml before packaging, so the list follows
# go.mod on every release instead of being kept by hand.
#
#   scripts/third-party-notices.sh [OUTPUT]   (default: build/THIRD_PARTY_NOTICES)
#
# Fails when a linked module ships no license file.
set -eu

out=${1:-build/THIRD_PARTY_NOTICES}
pkg=./cmd/orca-tui
platforms="darwin/amd64 darwin/arm64 linux/amd64 linux/arm64"
GO=${GO:-go}

mkdir -p "$(dirname "$out")"
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

# Every module linked into the binary on any release platform (the main
# module itself excluded), as "path version dir".
for p in $platforms; do
	GOOS=${p%/*} GOARCH=${p#*/} CGO_ENABLED=0 $GO list -deps \
		-f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' "$pkg"
done | sort -u >"$tmp"

rule='================================================================================'

# section NAME DIR: every license, copying, notice and patents file at the
# top of DIR.
section() {
	found=0
	printf '%s\n%s\n%s\n' "$rule" "$1" "$rule"
	for f in "$2"/*; do
		[ -f "$f" ] || continue
		case $(basename "$f" | tr '[:upper:]' '[:lower:]') in
		licence* | license* | copying* | notice* | patents*)
			printf '\n--- %s ---\n\n' "$(basename "$f")"
			cat "$f"
			found=1
			;;
		esac
	done
	if [ "$found" = 0 ]; then
		echo "third-party-notices: no license file for $1 in $2" >&2
		exit 1
	fi
	printf '\n'
}

{
	echo "orca-tui embeds the Go standard library and the third-party Go modules"
	echo "below. Each is distributed under its own license, reproduced here."
	echo "orca-tui itself is under the 0BSD license (LICENSE)."
	echo
	goroot=$($GO env GOROOT)
	# Some packagings (Homebrew) keep the license one level above GOROOT.
	[ -f "$goroot/LICENSE" ] || goroot=$(dirname "$goroot")
	section "Go standard library $($GO env GOVERSION)" "$goroot"
	while read -r path version dir; do
		section "$path $version" "$dir"
	done <"$tmp"
} >"$out"

echo "wrote $out ($(wc -l <"$tmp" | tr -d ' ') modules)" >&2
