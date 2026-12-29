#!/bin/sh
# Builds dist/OpenCourseAuthor.app for Apple and Intel Macs, plus a .dmg for
# people and a .zip for updates.
#
#   VERSION     version number, for example 0.1.0
#   UPDATE_URL  address of the signed update manifest (optional)
#   UPDATE_KEY  public key for updates, base64 (optional)
#   SIGN_ID     "Developer ID Application: ..." (optional, needed for releases)
#   NOTARY      notarytool keychain profile (optional, needed for releases)
set -eu
cd "$(dirname "$0")/.."
VERSION=${VERSION:-0.0.0}
APP=dist/OpenCourseAuthor.app
sh scripts/fetch-h5p.sh
rm -rf "$APP" dist/OpenCourseAuthor-"$VERSION"-*
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources" dist/build

export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0 CGO_CFLAGS=-mmacosx-version-min=13.0 CGO_LDFLAGS=-mmacosx-version-min=13.0
flags="-s -w -X main.version=$VERSION -X main.updateURL=${UPDATE_URL:-} -X main.updateKey=${UPDATE_KEY:-}"
GOARCH=arm64 go build -trimpath -tags production -ldflags "$flags" -o dist/build/arm64 . & arm=$!
GOARCH=amd64 go build -trimpath -tags production -ldflags "$flags" -o dist/build/amd64 . & intel=$!
wait $arm; wait $intel
lipo -create -output "$APP/Contents/MacOS/OpenCourseAuthor" dist/build/arm64 dist/build/amd64
sed "s/@VERSION@/$VERSION/g" scripts/Info.plist > "$APP/Contents/Info.plist"
icons=dist/build/icon.iconset
mkdir -p $icons
sips -s format png scripts/icon.svg --out dist/build/icon.png >/dev/null
for size in 16 32 128 256 512; do
	sips -z $size $size dist/build/icon.png --out $icons/icon_${size}x$size.png >/dev/null
	sips -z $((size * 2)) $((size * 2)) dist/build/icon.png --out $icons/icon_${size}x$size@2x.png >/dev/null
done
iconutil -c icns -o "$APP/Contents/Resources/icon.icns" $icons
cp LICENSE "$APP/Contents/Resources/LICENSE.txt"
cp third_party/h5p/core/LICENSE.txt "$APP/Contents/Resources/H5P-LICENSE.txt"

if [ -n "${SIGN_ID:-}" ]; then
	codesign --force --options runtime --timestamp --sign "$SIGN_ID" "$APP"
else
	echo "Not signed for distribution: macOS will warn on other computers."
	codesign --force --sign - "$APP"
fi
codesign --verify --strict "$APP"

zip="dist/OpenCourseAuthor-$VERSION-darwin-universal.zip"
# Without extra Mac attributes: they would become files that break the signature.
pack() { ditto -c -k --norsrc --noextattr --noacl --keepParent "$APP" "$zip"; }
if [ -n "${NOTARY:-}" ]; then
	pack
	xcrun notarytool submit "$zip" --keychain-profile "$NOTARY" --wait
	xcrun stapler staple "$APP"
	rm "$zip"
fi
pack

# The updater refuses a broken package, so check it here.
rm -rf dist/check && mkdir dist/check
unzip -q "$zip" -d dist/check
codesign --verify --strict dist/check/OpenCourseAuthor.app
rm -rf dist/check dist/dmg && mkdir dist/dmg
cp -R "$APP" dist/dmg/ && ln -s /Applications dist/dmg/Applications
# On the computers of GitHub this often fails at first with "Resource busy".
try=1
until hdiutil create -ov -volname OpenCourseAuthor -srcfolder dist/dmg -format UDZO "dist/OpenCourseAuthor-$VERSION-mac.dmg"; do
	[ $try -lt 6 ] || exit 1
	try=$((try + 1))
	sleep 10
done
rm -rf dist/dmg dist/build
ls -lh dist
