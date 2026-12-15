# AGENTS.md

Go desktop app (Gio UI) that sets CardDAV contact photos from Immich face crops. User-facing setup is in `README.md`.

## Commands

- Full check, in this order: `gofmt -l .` (must print nothing), `golangci-lint run`, `go test ./...`.
- Single test: `go test -run TestSetPhoto .` (the whole module is one package).
- Build: `go build .`. Linux needs cgo and the Gio headers; the apt list is in `.github/workflows/release.yml`.
- Windows: `CGO_ENABLED=0 GOOS=windows go build .` works without cgo.
- Release snapshot: `goreleaser build --snapshot --clean` writes to `dist/`.
- Pre-commit: `pre-commit install` once. `pre-commit run --all-files` only sees tracked or staged files, so stage new files first or hooks silently skip.

## Layout

- Single `package main`, no subpackages. Fyne was removed; don't reintroduce it.
- `main.go`: Gio UI. State lives on `gioUI`, guarded by `mu`; the event loop runs in a goroutine, `app.Main()` on the main thread.
- `carddav.go`: CardDAV REPORT and PUT, vCard parsing, photo decode and encode.
- `immich.go`: Immich HTTP client (`x-api-key` header), face-centred crop (`avatar`), and `setAvatar` which ties download, crop, and save together.
- `carddav_test.go`: the only tests. There are no UI tests.

## Gotchas

- Gio threading: background goroutines must not touch `gioUI` state directly. Wrap changes in `g.update(func(){...})`, which locks and invalidates. Never call `update` from inside layout code, which already holds the lock; that deadlocks.
- Don't use `Window.Run`; it blocks the calling goroutine.
- Contact names are "First Last", built from vCard `N`, falling back to `FN`. Immich matching uses the same string.
- Saving a photo uses `If-Match` with the contact's ETag. After a save the app reloads the full contact list. Don't cache ETags.
- vCard PHOTO format depends on `VERSION`: 4.x uses a `data:` URI, anything else uses `ENCODING=b`.
- Immich endpoints in use: `/api/search/person`, `/api/search/metadata`, `/api/faces`, `/api/assets/{id}/thumbnail`, `/api/people/{id}/thumbnail`. None are covered by tests and they haven't been verified against a live server, so check them against a real instance when changing the Immich client.
- Config is stored in `os.UserConfigDir()/contact-immich-picker/config.json`, mode 0600. Passwords and the API key are plain text in that file.
- Linux binary needs glibc 2.34 or newer (`objdump -T <bin> | grep -o 'GLIBC_[0-9.]*' | sort -uV | tail -1`).
- UPX packs only the Linux build (`.goreleaser.yaml`). Windows stays unpacked on purpose.
- `.golangci.yml` uses the `standard` linter set. The `golangci-lint-full` pre-commit hook runs with `--fix`, so it can rewrite files on commit.
- No UI tests exist. For UI changes, run the app (`go run .`) and check the window.
