# DVR Viewer: notes for Claude

Plays the recordings on Teswell vehicle DVR SD cards (browser, Wails desktop app for
Mac/Windows/Linux, Android via gomobile). Go module `github.com/dlfarl2/dvr-viewer`.
How it's built and released: `docs/DEVELOPING.md`. The card's format: `docs/FORMAT.md`.
The README is the user guide; keep it in step with the app.

## Rules
- **The card is read-only.** Never write to a card or a card image, not even to test.
- **No card data in the repository:** no card images or pieces of them, no real GPS
  positions, places, dates or times of drives, and nothing about the owner's vehicle or
  installation (vehicle type, cameras fitted, mounting, card size). Tests use made-up
  data: positions near 40.x, -105.x and neutral times like 2026-06-15 14:30:00. Tests
  run on a made-up card (`internal/testcard`); the real card is checked by hand.
- **When asked a question, answer it; don't change code** until asked. When the request
  says "suggest" or "answer before making changes", wait for approval.
- **Show before building:** for new things on screen, offer a mockup (a screenshot of the
  real app with the change drawn in) and wait for approval before building it.
- **Docs with every change:** update the README (the user guide) whenever what users see or
  do changes, and `docs/FORMAT.md` whenever something new is learned about the card's data.
- **The owner's card data stays local:** analysis of it (positions, dates, times, report
  contents) happens in throwaway files that are deleted afterwards, never committed. Tests
  name recordings by role and moments by seconds from the recording's start.
- **Ask for the user manuals** (the recorder's and DVR Player's) when the recorder's
  behaviour is unclear, rather than guessing.
- **Feature ideas** are GitHub issues labelled `idea`. Read the matching one before
  researching a feature, and add new findings to it.
- **Work on a branch, merge by pull request.** Push the branch and open a pull request; never
  push to `main` directly, not even a fast-forward. Merge only when the owner approves (the
  owner can ask for the merge, then use the PR's merge, not a local one): every push to `main`
  that touches the app starts test builds for all four systems. Squash-merge, so each PR is
  one commit on `main` (its title ending in the PR number); the PR keeps the details. The
  repository deletes a branch when its PR is merged, so no clean-up is needed.
- **Publish only when asked.** Pushing `release/next.md` to `main` publishes a release, so
  don't create or change it otherwise. Version numbers follow "Version numbers" in
  `docs/DEVELOPING.md` (no alpha versions). The release PR also moves `VERSION` to the next
  minor version (the release takes its number from `release/next.md`, not `VERSION`).
- **Signing keys** are only on the owner's computer and in the `RELEASE_KEYS` secret.
  Never read, print or ask for them, or for tokens.

## Checks before committing
- `go vet ./...` and `go test ./...` (about 3 minutes; the tests that need a whole card run
  on the made-up one in `internal/testcard`, and anything that can't run without ffmpeg or
  Node.js is skipped with a message saying what to install)
- `node dev/check-web.js` (the page scripts share one global scope: no name clashes)
- `node dev/check-i18n.js` (all 9 languages have every message). New text needs all 9
  languages; if it reports a character missing from the bundled font, run
  `dev/make-cjk-fonts.py` with the Noto Sans SC, TC and JP fonts.
- Viewer changes: also check them in a real browser (`dev/check-web.js` only checks for
  name clashes).
- Desktop: `cd desktop && go vet -tags desktop,production,webkit2_41 ./...` (Linux needs
  `libwebkit2gtk-4.1-dev`)

## Conventions
- **Text the user sees** goes through `t(key)` with an entry in all 9 files in
  `dvr/web/i18n/`. Plurals use `Intl.PluralRules` forms. Match each file's quote style.
- **The viewer** is plain scripts in `dvr/web/` (no build step, no modules); the map
  window has its own page (`map.html`, `mapwin.js`).
- **Release notes and the guide** are written for users: plain words, no internal names.
