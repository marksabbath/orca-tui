#!/bin/sh
# Prints the CHANGELOG.md section of a release tag, for the GitHub Release.
#
#   scripts/release-notes.sh v0.1.0 [CHANGELOG.md]
#
# Fails when the tag is not SemVer (vMAJOR.MINOR.PATCH[-PRERELEASE]), when
# its section is missing or empty, or when a final release still reads
# "Unreleased". A pre-release without its own section uses [Unreleased].
set -eu

tag=${1:?usage: release-notes.sh vX.Y.Z [CHANGELOG.md]}
file=${2:-CHANGELOG.md}

semver='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'
if ! printf '%s\n' "$tag" | grep -Eq "$semver"; then
	echo "release-notes: $tag is not a SemVer tag (vMAJOR.MINOR.PATCH[-PRERELEASE])" >&2
	exit 1
fi
version=${tag#v}

# section NAME: the body under "## [NAME]" up to the next "## [" heading,
# without the link definitions at the end of the file.
section() {
	awk -v name="$1" '
		index($0, "## [" name "]") == 1 { found = 1; next }
		found && /^## \[/ { exit }
		found && /^\[[^]]+\]: / { next } # link definitions at the end of the file
		found { print }
	' "$file"
}

heading=$(awk -v name="$version" 'index($0, "## [" name "]") == 1 { print; exit }' "$file")
case $version in
*-*) prerelease=1 ;;
*) prerelease=0 ;;
esac

if [ -n "$heading" ]; then
	case $heading in
	*Unreleased* | *unreleased*)
		if [ "$prerelease" = 0 ]; then
			echo "release-notes: set the release date of [$version] in $file before tagging" >&2
			exit 1
		fi
		;;
	esac
	notes=$(section "$version")
elif [ "$prerelease" = 1 ]; then
	notes=$(section "Unreleased")
else
	echo "release-notes: $file has no section for [$version]" >&2
	exit 1
fi

if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
	echo "release-notes: the $file section for $tag is empty" >&2
	exit 1
fi
printf '%s\n' "$notes"
