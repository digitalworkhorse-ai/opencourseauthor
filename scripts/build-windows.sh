#!/bin/sh
# Builds the Windows program and, where makensis is installed, the installer.
# Works on Windows (Git Bash), macOS and Linux.
#
#   VERSION     version number, for example 0.1.0
#   UPDATE_URL  address of the signed update manifest (optional)
#   UPDATE_KEY  public key for updates, base64 (optional)
set -eu
cd "$(dirname "$0")/.."
VERSION=${VERSION:-0.0.0}
sh scripts/fetch-h5p.sh
mkdir -p dist
rm -f dist/OpenCourseAuthor-"$VERSION"-windows-*

# Icon, version and the settings for sharp text go into the program.
trap 'rm -f rsrc_windows_amd64.syso dist/info.json' EXIT
cat > dist/info.json <<JSON
{"fixed": {"file_version": "$VERSION", "product_version": "$VERSION"},
 "info": {"0409": {"FileVersion": "$VERSION", "ProductVersion": "$VERSION", "CompanyName": "Digital Workhorse UG (haftungsbeschränkt)",
  "FileDescription": "OpenCourseAuthor", "ProductName": "OpenCourseAuthor", "LegalCopyright": "AGPL-3.0"}}}
JSON
go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0 generate syso -arch amd64 -icon scripts/icon.ico \
	-manifest scripts/windows.manifest -info dist/info.json -out rsrc_windows_amd64.syso
exe=OpenCourseAuthor-$VERSION-windows-amd64.exe
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -tags production -o "dist/$exe" \
	-ldflags "-s -w -H windowsgui -X main.version=$VERSION -X main.updateURL=${UPDATE_URL:-} -X main.updateKey=${UPDATE_KEY:-}" .

if command -v makensis >/dev/null; then
	# The options need a dash: Git Bash would turn a slash into a path.
	makensis -V2 -DVERSION="$VERSION" -DPROGRAM="../dist/$exe" -DTARGET="../dist/OpenCourseAuthor-$VERSION-windows-setup.exe" scripts/windows.nsi
else
	echo "makensis is missing: no installer."
fi
ls -lh dist/OpenCourseAuthor-"$VERSION"-windows-*
