# Releasing

Goal: one download, no other software needed, and updates that install themselves.

## Publish a version

1. Write `docs/releases/<version>.md`. It becomes the text of the release.
2. Test on a Mac, then commit and push.
3. `git tag v<version> && git push origin v<version>`

The workflow `release.yml` tests, builds for Mac and Windows, installs and starts the program, signs the updates and publishes everything on GitHub. If a step fails, nothing is published. Installed programs find the new version within a day.

To try the build without publishing, start the workflow "Release" by hand. The packages and a picture of the Windows window are attached to the run.

## Set up once

**Update key.** The publisher runs `sh scripts/create-update-key.sh` and commits `scripts/update-key.pub`. Keep a copy of the private key in a safe place: without it, installed programs accept no more updates.

**Mac certificate.** Without it macOS blocks the program until the user allows it in the system settings. It must belong to the publisher. `scripts/add-mac-certificate.sh` puts these secrets on GitHub, and from then on the workflow signs:

| Secret | Content |
| --- | --- |
| `MAC_CERTIFICATE`, `MAC_CERTIFICATE_PASSWORD` | "Developer ID Application" certificate with its key, valid until January 2028 |
| `NOTARY_KEY`, `NOTARY_KEY_ID`, `NOTARY_ISSUER` | App Store Connect API key with the role "Developer", only for the notarization |

**Windows.** The program is not signed, so SmartScreen warns at first.

## Build on your own computer

`scripts/build-mac.sh` and `scripts/build-windows.sh` explain their settings at the top. The Windows installer needs `makensis`.

## Updates

The program looks for a new version after the start and once a day, loads it in the background and asks once whether to restart. It installs only packages signed with our update key. If the new version is broken, it goes back to the old one.

To try it without publishing, build two versions with `UPDATE_URL=http://127.0.0.1:8744/manifest.json` and a test key, create the manifest as in `release.yml` and serve the folder locally.

## Website and editor in the browser

`sh scripts/build-web.sh` writes three folders to `dist/web`. Each has its own address on Cloudflare, set in `web/*.jsonc`:

| Folder | Address | Content |
| --- | --- | --- |
| `site` | opencourseauthor.com | Website, from `web/site` |
| `editor` | editor.opencourseauthor.com | The program, compiled for the browser |
| `play` | play.opencourseauthor.com | Preview. Exercises run scripts, so it must not share an address with the editor |

To publish: `npx wrangler deploy -c web/site.jsonc`, the same for `editor` and `play`. The download buttons always lead to the latest release on GitHub.

To try it, set `SITE`, `EDITOR` and `PLAY` to three ports of 127.0.0.1 and serve the folders there.

## Still open

- Signing for Mac and Windows
- Linux package
- Check the licences again after `fetch-h5p.sh -update`, see [third-party components](THIRD-PARTY.md)
