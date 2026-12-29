#!/bin/sh
# Run once, by the publisher. Creates the key that signs updates, gives the
# private part to the release workflow on GitHub and the public part to Git.
set -eu
cd "$(dirname "$0")/.."
key=${1:-$HOME/OpenCourseAuthor-update.key}
if [ -e "$key" ] || [ -e scripts/update-key.pub ]; then
	echo "There is already a key. A new one would cut off all installed programs from updates."
	exit 1
fi
umask 077
go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0 updater genkey -out "$key" >/dev/null
grep -v -- ----- "$key.pub" | tr -d '\n' > scripts/update-key.pub
rm "$key.pub"
chmod 644 scripts/update-key.pub
gh secret set UPDATE_PRIVATE_KEY < "$key"
echo "Done. Keep a copy of this file in a safe place, for example a password manager:"
echo "  $key"
