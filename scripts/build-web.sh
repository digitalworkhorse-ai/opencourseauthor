#!/bin/sh
# Builds the website into dist/web: "site" (opencourseauthor.com), "editor"
# (editor.…) and "play" (play.…, the preview, which must have its own address).
# With the argument "site" it builds only dist/web/site, which needs neither the
# H5P files nor wasm, and leaves the other folders alone.
#
#   SITE, EDITOR, PLAY  addresses, for a local test for example http://localhost:8951
#   VERSION             part of the addresses, so that browsers load new files
set -eu
cd "$(dirname "$0")/.."
SITE=${SITE:-https://opencourseauthor.com}
EDITOR=${EDITOR:-https://editor.opencourseauthor.com}
PLAY=${PLAY:-https://play.opencourseauthor.com}
VERSION=${VERSION:-$(git rev-parse --short HEAD)}
export SITE EDITOR PLAY VERSION
case ${1:-} in
'') ;;
site)
	rm -rf dist/web/site
	mkdir -p dist/web
	cp -R web/site dist/web/site
	exec go run scripts/web-pages.go dist/web/site
	;;
*)
	echo "usage: $0 [site]" >&2
	exit 2
	;;
esac
sh scripts/fetch-h5p.sh
rm -rf dist/web
mkdir -p dist/web/editor dist/web/play
GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o dist/web/editor/editor.wasm ./web & build=$!
(cd third_party/h5p && zip -qr -X ../../dist/web/editor/h5p.zip core editor -x '*/.git/*' '*/.git') & pack=$!
wait $build; wait $pack
cp third_party/h5p/content-types.zip dist/web/editor/
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/editor/*.js app/ui/*.js app/ui/*.css web/editor/*.css web/editor/icon.svg web/editor/_headers dist/web/editor/
cp web/play/* dist/web/play/
[ ! -d web/site ] || cp -R web/site dist/web/site
size=$(cat dist/web/editor/editor.wasm dist/web/editor/*.zip | wc -c | tr -d ' ')
SIZE=$size go run scripts/web-pages.go
ls -lh dist/web/editor/*.wasm dist/web/editor/*.zip
