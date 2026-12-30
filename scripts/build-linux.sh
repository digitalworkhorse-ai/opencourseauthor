#!/bin/sh
# Builds the package for Ubuntu and Debian. Works on Linux, for the processor
# of the computer. Needs libgtk-4-dev, libwebkitgtk-6.0-dev, librsvg2-bin.
#
#   VERSION     version number, for example 0.1.0
#   LINUX_REPO  address of the folder with the packages (optional). Ubuntu then
#               finds new versions there, signed with scripts/linux-key.asc.
set -eu
cd "$(dirname "$0")/.."
VERSION=${VERSION:-0.0.0}
id=com.opencourseauthor.app
arch=$(dpkg --print-architecture)
sh scripts/fetch-h5p.sh
mkdir -p dist
rm -f dist/OpenCourseAuthor-*-linux-*.deb
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
chmod 755 "$root"
put() { install -D -m 644 "$1" "$root/$2"; }

mkdir -p "$root/usr/bin" "$root/DEBIAN"
CGO_ENABLED=1 go build -trimpath -tags production -ldflags "-s -w -X main.version=$VERSION" -o "$root/usr/bin/opencourseauthor" .
put scripts/linux.desktop usr/share/applications/$id.desktop
put scripts/linux-mime.xml usr/share/mime/packages/$id.xml
put scripts/icon.svg usr/share/icons/hicolor/scalable/apps/$id.svg
for size in 48 128 256; do
	rsvg-convert -w $size -h $size scripts/icon.svg -o "$root/icon.png"
	put "$root/icon.png" usr/share/icons/hicolor/${size}x$size/apps/$id.png
	rm "$root/icon.png"
done
put scripts/linux.apparmor etc/apparmor.d/opencourseauthor
echo /etc/apparmor.d/opencourseauthor > "$root/DEBIAN/conffiles"
cat > "$root/DEBIAN/postinst" <<'POSTINST'
#!/bin/sh
set -e
if [ "$1" = configure ] && aa-enabled --quiet 2>/dev/null; then
	apparmor_parser -r -T -W /etc/apparmor.d/opencourseauthor || true
fi
POSTINST
chmod 755 "$root/DEBIAN/postinst"
put LICENSE usr/share/doc/opencourseauthor/copyright
put third_party/h5p/core/LICENSE.txt usr/share/doc/opencourseauthor/H5P-LICENSE.txt

if [ -n "${LINUX_REPO:-}" ]; then
	put scripts/linux-key.asc usr/share/keyrings/opencourseauthor.asc
	mkdir -p "$root/etc/apt/sources.list.d"
	cat > "$root/etc/apt/sources.list.d/opencourseauthor.sources" <<SOURCE
Types: deb
URIs: $LINUX_REPO
Suites: ./
Architectures: $arch
Signed-By: /usr/share/keyrings/opencourseauthor.asc
SOURCE
	echo /etc/apt/sources.list.d/opencourseauthor.sources >> "$root/DEBIAN/conffiles"
fi

cat > "$root/DEBIAN/control" <<CONTROL
Package: opencourseauthor
Version: $VERSION
Architecture: $arch
Maintainer: Digital Workhorse UG (haftungsbeschränkt) <kontakt@digitalworkhorse.de>
Homepage: https://opencourseauthor.com
Section: education
Priority: optional
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: libc6 (>= 2.39), libgtk-4-1 (>= 4.14), libwebkitgtk-6.0-4 (>= 2.44), ca-certificates
Recommends: gstreamer1.0-plugins-good, gstreamer1.0-libav
Description: Authoring tool for interactive learning content
 Create quizzes, texts with blanks, interactive videos and other H5P
 exercises, for example for Moodle. Works without an account and offline.
CONTROL
dpkg-deb --root-owner-group -b "$root" "dist/OpenCourseAuthor-$VERSION-linux-$arch.deb"
