#!/bin/sh
# Makes a folder with .deb files into a source for apt: Packages and the signed
# InRelease. The key must be in the keyring of gpg.
set -eu
cd "$1"
apt-ftparchive packages . > Packages
apt-ftparchive -o APT::FTPArchive::Release::Origin=OpenCourseAuthor -o APT::FTPArchive::Release::Label=OpenCourseAuthor \
	-o "APT::FTPArchive::Release::Architectures=$(sed -n 's/^Architecture: //p' Packages | sort -u | xargs)" release . > Release.tmp
gpg --batch --yes --clearsign -o InRelease Release.tmp
rm Release.tmp
