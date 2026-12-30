#!/bin/sh
# Downloads the H5P core and editor (GPL-3.0) at fixed versions and the content
# types. The library for formulas only exists as source, so it is built here
# (needs Node.js). With -update it accepts new versions of the content types.
set -eu
cd "$(dirname "$0")/.."
fetch() {
	dir=third_party/h5p/$1
	[ "$(git -C "$dir" rev-parse HEAD 2>/dev/null)" = "$3" ] && return
	[ -d "$dir/.git" ] || git init -q "$dir"
	git -C "$dir" fetch -q --depth 1 "https://github.com/h5p/$2" "$3"
	git -C "$dir" checkout -q --detach "$3"
	echo "$1: $3"
}
fetch core h5p-php-library 8cafe4ddb3c586014152b672908027a61197a6fc
fetch editor h5p-editor-php-library ae7fdd2f9d230ee4a47859a08f1de8641a26bdaa
fetch math h5p-math-display d9a6233533c02d0d86286eca6fb390991a007767
(
	cd third_party/h5p/math
	[ "$(cat dist/.built 2>/dev/null)" = "$(git rev-parse HEAD)" ] && exit
	npm ci --ignore-scripts --no-audit --no-fund --silent
	rm -rf dist
	npm run --silent build >/dev/null
	rm -rf node_modules
	git rev-parse HEAD >dist/.built
)
go run scripts/content-types.go "$@"
