#!/bin/sh
# Run once, by the publisher. Creates the key that signs the packages for
# Ubuntu, gives the private part to the release workflow on GitHub and the
# public part to Git. Needs gpg.
set -eu
cd "$(dirname "$0")/.."
key=${1:-$HOME/OpenCourseAuthor-linux.key}
if [ -e "$key" ] || [ -e scripts/linux-key.asc ]; then
	echo "There is already a key. A new one would cut off all installed programs from updates."
	exit 1
fi
umask 077
GNUPGHOME=$(mktemp -d)
export GNUPGHOME
trap 'gpgconf --kill all; rm -rf "$GNUPGHOME"' EXIT
gpg --batch --quiet --passphrase '' --quick-gen-key 'OpenCourseAuthor <kontakt@digitalworkhorse.de>' ed25519 sign never
gpg --batch --armor --export-secret-keys > "$key"
gpg --batch --armor --export > scripts/linux-key.asc
chmod 644 scripts/linux-key.asc
gh secret set LINUX_PRIVATE_KEY < "$key"
echo "Done. Keep a copy of this file in a safe place, for example a password manager:"
echo "  $key"
