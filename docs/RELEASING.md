# Releasing

Goal: one download, no other software needed, and updates that install themselves.

## Publish a version

1. Write `docs/releases/<version>.md`. It becomes the text of the release.
2. Test on a Mac, then commit and push.
3. `git tag v<version> && git push origin v<version>`

**Release branch.** When the default branch already holds work for a later version, the pending version is prepared on `release/<major.minor>`, starting from the last commit that belongs to it. Required fixes go to that branch and also into the default branch. The publisher takes the release from the release branch, including the editor and preview in the browser, and sets the tag there.

The workflow `release.yml` tests, builds for Mac, Windows and Ubuntu, installs and starts the program, signs the updates and publishes everything on GitHub. On Windows it runs the Go tests before building, then installs, starts and uninstalls the program. Nobody clicks through opening, changing and saving in the Windows window. If a step fails, nothing is published. Installed programs find the new version within a day.

To try the build without publishing, start the workflow "Release" by hand. The packages and pictures of the Windows and Linux windows are attached to the run.

## Set up once

**Update key.** The publisher runs `sh scripts/create-update-key.sh` and commits `scripts/update-key.pub`. Keep a copy of the private key in a safe place: without it, installed programs accept no more updates.

**Linux key.** The publisher runs `sh scripts/create-linux-key.sh` and commits `scripts/linux-key.asc`. Keep a copy of the private key here too.

**Mac certificate.** Without it macOS blocks the program until the user allows it in the system settings. It must belong to the publisher. `scripts/add-mac-certificate.sh` puts these secrets on GitHub, and from then on the workflow signs:

| Secret | Content |
| --- | --- |
| `MAC_CERTIFICATE`, `MAC_CERTIFICATE_PASSWORD` | "Developer ID Application" certificate with its key, valid until January 2028 |
| `NOTARY_KEY`, `NOTARY_KEY_ID`, `NOTARY_ISSUER` | App Store Connect API key with the role "Developer", only for the notarization |

**Windows.** The program is not signed, so SmartScreen warns at first.

## Build on your own computer

`scripts/build-mac.sh`, `scripts/build-windows.sh` and `scripts/build-linux.sh` explain their settings at the top. The Windows installer needs `makensis`.

## Updates

The program looks for a new version after the start and once a day, loads it in the background and asks once whether to restart. It installs only packages signed with our update key. If the new version is broken, it goes back to the old one.

On Ubuntu and Debian the program does not update itself. The package adds the release on GitHub as a source for apt, so new versions come with the normal system updates. `scripts/linux-repo.sh` writes and signs the two files that apt needs, `Packages` and `InRelease`.

To try it without publishing, build two versions with `UPDATE_URL=http://127.0.0.1:8744/manifest.json` and a test key, create the manifest as in `release.yml` and serve the folder locally.

## Website and editor in the browser

`sh scripts/build-web.sh` writes three folders to `dist/web`. Each has its own address on Cloudflare, set in `web/*.jsonc`:

| Folder | Address | Content |
| --- | --- | --- |
| `site` | opencourseauthor.com | Website, from `web/site` |
| `editor` | editor.opencourseauthor.com | The program, compiled for the browser |
| `play` | play.opencourseauthor.com | Preview. Exercises run scripts, so it must not share an address with the editor |

**Website.** CI deploys it from the default branch, as set up in `.gitlab-ci.yml`. This happens when a push changes `web/site`, `web/site.jsonc`, `scripts/build-web.sh` or `scripts/web-pages.go`, and only after the tests have passed. A pipeline started by hand on the default branch deploys too, for example for the first upload. CI needs the variables `CLOUDFLARE_API_TOKEN` and `CLOUDFLARE_ACCOUNT_ID`; never commit their values. Without them, and in merge requests, CI only does a dry run and uploads nothing. On GitHub, `.gitlab-ci.yml` does nothing.

The website must only describe features of the released version. So texts for a new version reach the default branch only together with that release.

`sh scripts/build-web.sh site` builds only the website, without the H5P files and wasm.

**Editor and preview.** They are part of publishing a version and are uploaded by hand, after `sh scripts/build-web.sh`: `npx wrangler deploy -c web/editor.jsonc`, the same for `play`.

The download buttons always lead to the latest release on GitHub.

To try it, set `SITE`, `EDITOR` and `PLAY` to three ports of 127.0.0.1 and serve the folders there.

## Still open

- Signing for Windows
- Packages for other Linux systems and for ARM processors
- Check the licences again after `fetch-h5p.sh -update`, see [third-party components](THIRD-PARTY.md)
