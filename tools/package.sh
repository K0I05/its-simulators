#!/bin/sh
# Builds a download for each simulator and system in dist/:
#
#	tools/package.sh                         everything
#	tools/package.sh smsign                  one simulator
#	SYSTEMS=windows/amd64 tools/package.sh   one system
set -eu
cd "$(dirname "$0")/.."
root=$PWD
systems=${SYSTEMS:-windows/amd64 linux/amd64 linux/arm64 darwin/arm64}
[ $# -gt 0 ] || set -- $(ls cmd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p dist
for name; do
	for system in $systems; do
		os=${system%/*} arch=${system#*/}
		label=$os
		[ "$os" != darwin ] || label=macos
		folder=$name-$label-$arch
		suffix=
		[ "$os" != windows ] || suffix=.exe
		mkdir "$work/$folder"
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "$work/$folder/$name$suffix" "./cmd/$name"
		cp "cmd/$name/README.md" LICENSE "$work/$folder/"
		[ ! -d "cmd/$name/images" ] || cp -r "cmd/$name/images" "$work/$folder/"
		rm -f "dist/$folder.zip"
		(cd "$work" && zip -qr "$root/dist/$folder.zip" "$folder")
		echo "dist/$folder.zip"
	done
done
