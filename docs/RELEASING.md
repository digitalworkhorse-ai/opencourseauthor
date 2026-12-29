# Releasing

Goal: one download, no other software needed, and updates that install themselves.

## Mac

```sh
VERSION=0.1.0 \
UPDATE_URL=https://github.com/digitalworkhorse-ai/opencourseauthor/releases/latest/download/manifest.json \
UPDATE_KEY="<public key, base64 without the PEM lines>" \
SIGN_ID="Developer ID Application: ..." \
NOTARY=<notarytool profile> \
scripts/build-mac.sh
```

This creates in `dist/`:

- `OpenCourseAuthor-0.1.0-mac.dmg` for people. It runs on Apple and Intel Macs.
- `OpenCourseAuthor-0.1.0-darwin-universal.zip` for updates.

Without `SIGN_ID` and `NOTARY` the program works only on your own Mac without warnings.

## Updates

The program looks for a new version after the start and once a day, loads it in the background and asks once whether to restart.
It installs only packages signed with our update key. If the new version is broken, it goes back to the old one.

Create the key once. Keep the private key out of Git and make a backup: without it, installed programs accept no more updates.

```sh
go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0 updater genkey -out updater.key
```

For each release, put only the update packages in one folder and create the manifest:

```sh
go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0 updater manifest \
  -version 0.1.0 -key updater.key -output updates/manifest.json updates
```

Upload the packages and `manifest.json` to the GitHub release.

To try it without publishing, build two versions with `UPDATE_URL=http://127.0.0.1:8744/manifest.json` and serve the folder locally.

## Open before the first release

- Apple Developer ID certificate of the publisher, and notarization
- Update key
- Licences of the content types: H5P says that they are open source, mostly MIT, but 34 of the 117 libraries name no licence. Check them and list them in the program before anybody else gets it
- Windows installer and code signing, Linux package
