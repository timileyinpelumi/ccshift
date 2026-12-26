#!/usr/bin/env bash
# Writes THIRD_PARTY_LICENSES: the licence of every module built into ccshift, on any system it is
# released for. Run it after changing dependencies.   usage: scripts/licenses.sh
set -euo pipefail
cd "$(dirname "$0")/.."
modules=$(for os in linux darwin windows; do
	GOOS=$os go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/ccshift
done | sort -u)
{
	echo "ccshift is built with these modules. Their licences follow."
	echo
	echo "$modules" | awk 'NF { print "  " $1 " " $2 }'
	echo "$modules" | while read -r path version dir; do
		[ -n "$path" ] || continue
		files=$(find "$dir" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) | sort)
		[ -n "$files" ] || { echo "no licence found for $path" >&2; exit 1; }
		printf '\n%s\n%s %s\n\n' "----------------------------------------------------------------" "$path" "$version"
		echo "$files" | while read -r f; do cat "$f"; echo; done
	done
} > THIRD_PARTY_LICENSES
