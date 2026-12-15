# contact-immich-picker

A small desktop app that sets contact photos from [Immich](https://immich.app/). Pick a contact, find the matching person in Immich, choose a photo, and the app crops it to the face and saves it as the contact's photo on your CardDAV server.

![Contact Immich Picker](docs/screenshot.png)

## Download

Binaries for Linux (amd64) and Windows (amd64) are on the [latest release page](https://github.com/Marco98/contact-immich-picker/releases/latest).

- Linux: `contact-immich-picker_*_linux_amd64.tar.gz`
- Windows: `contact-immich-picker_*_windows_amd64.zip`

Each release includes a `checksums.txt` file.

## Setup

On first start the app opens the settings screen. You need:

- **CardDAV addressbook URL, user, and password** for your contacts server
- **Immich URL and API key** (Immich → Account Settings → API Keys), with these permissions:
  - `person.read`
  - `asset.read`
  - `asset.view`
  - `face.read`

Settings are stored in `config.json` in your user config directory:

- Linux: `~/.config/contact-immich-picker/config.json`
- Windows: `%AppData%\contact-immich-picker\config.json`

## Build from source

Requires Go (see `go.mod`). On Linux, cgo is needed and Gio's graphics headers must be installed. See the install steps in `.github/workflows/release.yml`.

```sh
go build .
```

Run the tests with `go test ./...`.

## Releases

Releases are built with [GoReleaser](https://goreleaser.com/). Push a version tag and the workflow in `.github/workflows/release.yml` publishes the binaries:

```sh
git tag v1.0.0
git push origin v1.0.0
```
