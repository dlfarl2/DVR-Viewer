# DVR Viewer: developer notes

View recordings from a Teswell vehicle DVR's SD card on Mac, Windows, Linux or Android,
without the vendor's Windows-only DvrPlayer. The card is opened read-only and nothing is
ever written to it.

The [README](../README.md) is the user guide, and downloads are on the
[Releases](https://github.com/dlfarl2/DVR-Viewer/releases) page. This page is for developers.

## What it does

- Plays every camera (singly or side by side, kept in sync) with the recorder's audio, at
  ½× to 4×, with a calendar of drives and a speed curve on the progress bar.
- GPS map of the drive (whole drive, the recording, or close up following the arrow), also
  in its own browser window; hard braking (from the G-sensor) and sharp turns marked.
- Search by place, road, time, stops, speed or driving event; routes the DVR logged after
  their video was recorded over.
- DVR health: problems the recorder itself logged, its log in plain words.
- Exports clips (QuickTime, or MP4 with ffmpeg), optionally several cameras in a grid with
  the time, speed and map drawn in.
- Nine languages.

How the card is laid out is in [docs/FORMAT.md](docs/FORMAT.md).

## Building

Needs Go 1.24 or newer (no Xcode or other tools).

```sh
./build.sh                 # all platforms -> dist/DVR-Viewer-<version>.zip
go run . /path/to/image    # run locally against an image file or folder

go test ./...             # the tests that need a whole card run on a made-up one
# The same tests on a real card image or partial image folder, if you have one:
DVR_TEST_IMAGE=/path/to/image DVR_TEST_OUT=/tmp/out go test -run TestExport -v ./dvr/
```

**The made-up test card** (`dvr/synthcard_test.go`) is what the export, layout, quality,
stream, place index, DVR log and reports tests run on when `DVR_TEST_IMAGE` isn't set, so
they run for everyone and in the builds on GitHub. It has ten recordings over three days
(two recorded over, one of them 6 seconds long as when the power goes off), four cameras
(camera 1 with sound, camera 2 at 720p), straight made-up roads near 40.x, -105.x with a
hard braking and a stop where one recording ends and the next starts, a DVR log and
tracking reports (plus one drive that has only reports). It is laid out like a real card
(`docs/FORMAT.md`) but each 64 KiB packet is made only when read, so it takes no memory
or disk. The pictures are two short test-pattern clips in `dvr/testdata`, made by
`dev/make-test-clips.sh` (ffmpeg); the tests that re-encode with ffmpeg (and the page checks that need Node.js) skip when
it isn't installed. `go test -v ./dvr/` lists every skipped test, and each skip says what
to install to make it run.

The tests name recordings by role (`testIDs` in the same file: A, B and C follow one
another, D is short, Other is on an earlier day), not by number, so they mean the same on
either card. To run them on a real card, `realIDs` holds the recording numbers on the
owner's full test card; another card needs its own numbers there (and its recordings need
to fit what the tests ask for, such as 4:48-long recordings and three or more cameras).

Before committing, also run the page checks (Node.js):

```sh
node dev/check-web.js      # the page scripts share one scope: no name defined twice
node dev/check-i18n.js     # every language has every message and plural form
```

After changing Chinese or Japanese text, regenerate the subset fonts with
`dev/make-cjk-fonts.py` (it takes the Noto Sans SC, TC and JP variable fonts).

## Testing the latest version (Mac)

Keep a clone of this repository and use the dev scripts, which pull the latest commit,
build it and start it:

1. One-time setup in Terminal (needs [Homebrew](https://brew.sh)):
   ```sh
   brew install go git
   cd ~/Development
   git clone https://github.com/dlfarl2/DVR-Viewer.git
   ```
2. In Finder, open `DVR-Viewer/dev` and double-click:
   - **Run Dev Build.command**: opens the test card image in `~/dvr-sample` (no password).
     To use another image or folder: `DVR_SOURCE=/path/to/image "dev/Run Dev Build.command"`.
   - **Run Dev Build (SD card).command**: reads the inserted SD card (asks for your password).
3. Quit with Ctrl+C in the Terminal window (or close it) before starting a newer build.

## Mac app

An installable Mac app (`desktop/`) shows the same viewer in its own window instead of a
browser tab. It is built with [Wails](https://wails.io), which uses the system's web view
(Safari's engine on the Mac), and reuses the `dvr` package unchanged:

- The `dvr` server runs inside the app on `127.0.0.1` on a fixed port (47815; Android uses
  47816), so settings saved by the page survive restarts, falling back to a random port if
  it is taken; the window opens
  that address with a one-time secret, and every request must carry the secret cookie, so
  other programs and web pages can't read the card through it (`dvr/native.go`).
- **SD card:** the app does not run as root. To read the card it uses macOS's
  `/usr/libexec/authopen`, which shows the standard password dialog and hands the app the
  opened disk, read-only (`desktop/card_darwin.go`, `desktop/fdpass.go`). The card is found
  with `diskutil` among external disks; disks laid out like the DVR's card (a small FAT32
  partition, the rest unpartitioned) are tried first.
- **Exports** are saved with a native Save As dialog (or a folder picker for several files);
  card images open with a native Open dialog. Links (map credits) open in the browser.
- **Build:** every push to `main` that touches `desktop/` or `dvr/` builds a universal app
  (Apple Silicon + Intel) and DMG on GitHub Actions (`.github/workflows/mac.yml`, script
  `desktop/build/build-mac.sh`); the DMG is a download on that run's Actions page.
  On a Mac with Go and the Xcode command line tools: `desktop/build/build-mac.sh`.
- **Not signed** with an Apple Developer ID (only an ad-hoc signature), so the first launch
  needs System Settings > Privacy & Security > *Open Anyway*. Signing and notarizing can be
  added to the build script later.
- **The map in its own window** opens in the user's browser at the app's local address
  through a one-time link that gives a map-only key (`dvr/mapsync.go`, `dvr/web/map.html`).
- The `desktop` folder is its own Go module (so the main module stays dependency-free).

## Windows app

The same `desktop/` app, built for 64-bit Windows 10/11 with an installer:

- The window uses Microsoft Edge **WebView2** (part of Windows 11 and current Windows 10);
  the installer points to Microsoft's download if it's missing.
- **SD card:** the app runs as an ordinary user. When the card is needed it starts a second
  copy of itself with administrator rights (the usual "Allow this app to make changes?"
  prompt). That copy finds the card among `\\.\PhysicalDriveN`, opens it read-only, hands
  the open disk to the app with `DuplicateHandle` and exits; the handle value comes back as
  its exit code (`desktop/card_windows.go`).
- Full screen video makes the window full screen (`/api/native/fullscreen`).
- **Build:** cross-built on Linux (no C compiler needed for Windows):
  `desktop/build/build-windows.sh` uses `go-winres` (icon, version info, manifest) and NSIS
  (`desktop/build/windows/installer.nsi`: Program Files, Start menu and optional desktop
  shortcut, uninstaller in Settings > Apps). GitHub Actions (`.github/workflows/windows.yml`)
  builds it; the installer is a download on that run's Actions page.
- **Not signed**, so SmartScreen warns about the installer ("More info" > "Run anyway") and
  the permission prompt shows "Unknown publisher".

## Linux app

The same `desktop/` app as `.deb` (Ubuntu 22.04+, Debian 12+, Mint, Pop!_OS) and `.rpm`
(Fedora 36+) packages, for Intel/AMD (amd64/x86_64) and ARM (arm64/aarch64):

- The window uses WebKitGTK 4.1 (a package dependency).
- **SD card:** when the card is needed, the app runs `pkexec dvr-viewer --open-card`, which
  shows the desktop's password prompt (polkit). That copy opens the card read-only, sends
  the open disk back over its standard output (a Unix socket, `SCM_RIGHTS`) and exits
  (`desktop/card_linux.go`). The installed polkit policy
  (`desktop/build/linux/com.dlfarl2.dvrviewer.policy`) allows only that mode and gives the
  prompt its message; the password is remembered for a few minutes.
- **Build:** `desktop/build/build-linux.sh` on Ubuntu 22.04 with `libgtk-3-dev`,
  `libwebkit2gtk-4.1-dev` and `rpm`; GitHub Actions (`.github/workflows/linux.yml`) builds
  both architectures; the packages are downloads on that run's Actions page.
- Installs `/usr/bin/dvr-viewer`, a menu entry, icons, the polkit policy and a read-me in
  `/usr/share/doc/dvr-viewer`.

## Version numbers

[Semantic versioning](https://semver.org): `MAJOR.MINOR.PATCH`, optionally with a test label.

**Before 1.0** (the version starts with 0: early, things may still change):
- `0.MINOR.0` (0.2.0, 0.3.0): new features, or a change to how something works.
- `0.x.PATCH` (0.2.1): fixes only, no new features.

**1.0.0** is the first finished version, released when:
- the features wanted for a first finished version are all in;
- it has been used on real cards for a few weeks with no known serious problems;
- each system (Mac, Windows, Linux, Android) has been installed and checked at least once;
- the user guide matches the app.

**From 1.0 on:**
- **MAJOR** (2.0.0): something that used to work stops working or needs users to act, such
  as dropping an older system version or resetting saved settings or data.
- **MINOR** (1.1.0): new features that change nothing for existing users.
- **PATCH** (1.0.1): fixes only.

**Labels** for versions that aren't finished:

| Label | Meaning | Who gets it |
|---|---|---|
| `-dev.N` | Every test build (N = the Actions run). Not a release. | Downloads on the run's Actions page, kept 3 days |
| `-beta.N` | Every feature planned for that version is in; from now on, fixes only | Release marked *Pre-release*; `testing` update channel only |
| `-rc.N` | Believed ready; if a week of use finds no problems, the same code is released without a label | Same as beta |
| none | The finished version | Everyone (`stable` and `testing` channels) |

Alpha versions (`-alpha.N`) are not used: test builds do that job. Betas and release
candidates are optional; a small version (a fix, or anything before 1.0 that has had a
few days of use as test builds) can go straight to the finished version.

**The `VERSION` file** holds the version being worked on. Right after a release it moves on
to the next minor version (after 0.1.0, to 0.2.0); if a fix is needed first, it becomes
0.1.1 instead.

**Limits** set by the Android version code (`android/build-apk.sh`): minor 0–99, patch 0–9,
beta and rc numbers 1–99.

## Releases and updates

- **Test builds:** pushes to `main` (and branch builds started by hand) build `VERSION` +
  `-dev.<run>` (see [Version numbers](#version-numbers)).
- **Releasing:** create or edit `release/next.md` (first line `# 0.1.0` or `# 0.2.0-beta.1`, then the release notes)
  and push it to `main`; or push an annotated tag `v0.1.0-beta.1` (its message is the notes);
  or use *Run workflow* on the Release workflow's Actions page. A version is released once
  (the workflow creates its tag). `.github/workflows/release.yml` builds every system,
  signs, and publishes the release (a pre-release for `-beta.N` and `-rc.N`) with the
  notes, plus the releases site (the `gh-pages` branch, served by GitHub Pages at
  https://dlfarl2.github.io/DVR-Viewer/): apt and rpm repositories (`stable`:
  releases; `testing`: also test versions) and signed update information
  (`updates/stable.json`, `updates/testing.json`).
- **Updates in the app** (`dvr/update.go`): the app checks the update information at start
  and daily, verifies its Ed25519 signature with the built-in public key and each download's
  SHA-256, then installs: Mac replaces the app bundle and restarts; Windows runs the new
  installer silently from a temporary copy of the app (UAC prompt); Linux upgrades the
  package through `pkexec dvr-viewer --update-package`; Android and the browser version
  open the release page.
- **Keys** (`dev/make-release-keys.sh`, run once on the owner's computer): Ed25519 update
  key, GPG repository key, Android release key; all in the `RELEASE_KEYS` secret; public
  halves in `dvr/update.go` and `release/keys/`. The release workflow publishes with the
  repository's own `GITHUB_TOKEN`; no other token is needed.
- **Notices:** `release/notices.sh` collects the licenses of everything built in
  (THIRD-PARTY-NOTICES.txt in each download).

## Android app

An Android version reads the card through a USB card reader plugged into the phone (USB-C
or OTG), for checking footage on the spot. It runs the same `dvr` code (via `mobile/` and
`gomobile`) and shows the same viewer in a WebView; a small Java class reads the card with
USB mass-storage commands, strictly read-only. Requires Android 10 or newer.

- **Build:** every push to `main` that touches the app builds an APK on GitHub Actions
  (`.github/workflows/android.yml`); the APK is a download (zipped) on that run's Actions
  page, visible when signed in to GitHub. Unzip it and copy the `.apk` to the phone.
- **Install:** copy the APK to the phone and open it (allow installing from that app when
  asked). Builds are signed with the same development key (`android/app/dev.keystore`),
  so each new build installs over the previous test build. Releases use the release key,
  so switching between a test build and a release means uninstalling first.
- **Use:** plug in the card reader, open DVR Viewer, choose *Allow* for the USB device.
  Exports are saved to `Downloads/DVR Viewer` (`.mov`; MP4 isn't available on Android).
- **Try the phone UI on a computer:** `go run ./dev/android-sim ~/dvr-sample`, then open the
  printed address in a narrow browser window.

## Project layout

| Path | What it is |
|---|---|
| `main.go` | Browser version: finds the card, starts the local server, opens the browser |
| `dvr/card.go`, `dvr/source.go`, `dvr/devices.go` | The card format (header, recording list, packets, streams); sources (raw device, image file, partial image folder); finding the card |
| `dvr/server.go`, `dvr/native.go` | Local web server and JSON/stream API (shared by all versions); desktop hooks and the secret-cookie guard |
| `dvr/gps.go`, `dvr/nofix.go` | GPS track from packet headers; leaving out positions written without a fix, and stale speeds |
| `dvr/events.go` | Hard braking (G-sensor) and sharp turns (GPS, confirmed by the G-sensor) |
| `dvr/placeindex.go`, `dvr/placesearch.go`, `dvr/placeroad.go`, `dvr/placearea.go`, `dvr/geocode.go` | Location index (saved per card), place, road and event search, OpenStreetMap look-ups |
| `dvr/reports.go`, `dvr/reportcache.go`, `dvr/reportroutes.go` | The DVR's JT/T 808 location reports (routes without video, DVR health), saved between openings; the DVR's own log |
| `dvr/mapsync.go` | The map in its own window: one-time link, map-only key, scene and position streams |
| `dvr/export.go`, `dvr/h264.go`, `dvr/mov.go`, `dvr/combine.go`, `dvr/render.go`, `dvr/maprender.go`, `dvr/jobs.go` | Clip export: packets to frames, QuickTime writer, grid layout and ffmpeg, drawing, map frames, background jobs |
| `dvr/update.go` | Signed update checks and installs |
| `dvr/web/` | The viewer (embedded at build time): `app.js` (player, map), `calendar.js`, `search.js`, `events.js`, `routes.js`, `health.js`, `popmap.js` and `map.html`/`mapwin.js` (map window), `i18n/` (9 languages) |
| `desktop/` | Installable desktop app (Wails): window, menus, card access (Mac `authopen`, Windows elevated helper, Linux `pkexec` helper), build scripts and installers |
| `mobile/`, `android/` | Android app: `gomobile` bridge, WebView host, read-only USB card reader |
| `docs/FORMAT.md` | The card's storage format |
| `release/` | Release notes, keys, update information and the package repositories' publishing script |
| `packaging/` | Launch scripts and user README in the release zip |
| `dev/` | Dev scripts (pull, build, run), web and translation checks, CJK font subsetting, `android-sim`, `make-test-card` |

## Test data

Card copies contain private video, audio and GPS positions, so they are **not** kept in
this repository (`.gitignore` excludes `*.bin`, `*.img` and `dvr-manifest.txt`). To test
without the card, make a partial card image: copy pieces of a card with `dd` into a folder
and list them in `dvr-manifest.txt` (format in `source.go` and `docs/FORMAT.md`). Open the
folder with **File → Open Card Image Folder…** in the desktop app (it isn't in the open
dialog), or give its path to `dvrv`. A partial copy never reads or writes the saved location index or
location log: those are named after the card and shared by every copy of it, and a copy
with holes would save them incomplete.

### Making a test SD card

`dev/make-test-card` writes a partial card image folder onto a spare SD card (16 GB or
larger), so the desktop and Android apps can be tested with a real SD card while the
original stays in the recorder. The card's header has to stay at sector 20480000 (about 10.5 GB in),
so the copied pieces are packed in right after it and the recording list is corrected to
their new positions. Recordings whose video wasn't copied are still listed, as "no data".

**This erases the spare card.** On a Mac:

```sh
diskutil list external                # find the spare card, e.g. /dev/disk6

# Optional: give it the same partition layout as the DVR's card (an 8.2 GB FAT32
# "NO NAME" partition with the recorder's empty folders, the rest unpartitioned).
diskutil partitionDisk /dev/disk6 MBR "MS-DOS FAT32" "NO NAME" 8.2G "Free Space" %noformat% R
(cd "/Volumes/NO NAME" && mkdir video audio picture alarm_video alarm_audio alarm_picture)

# Write the DVR data (after any re-partitioning).
diskutil unmountDisk /dev/disk6
sudo go run ./dev/make-test-card ~/dvr-sample /dev/rdisk6
diskutil eject /dev/disk6
```

The partition ends well before the DVR data starts at about 10.5 GB. The original card's
exact partition start and FAT volume ID weren't captured, so those details differ; the
apps don't use them.

The tool refuses internal or mounted disks and asks you to type the device name before
writing. It can also write an image file instead (`go run ./dev/make-test-card ~/dvr-sample
~/test-card.img`), which the desktop app opens via *Change source*. After writing, macOS may
say the card is unreadable; choose **Ignore** (don't initialize it).

## Credits

Browser video playback uses [JMuxer](https://github.com/samirkumardas/jmuxer)
(MIT License, see `dvr/web/jmuxer-LICENSE.txt`). Maps use [Leaflet](https://leafletjs.com)
(BSD 2-Clause, see `dvr/web/leaflet-LICENSE.txt`) with map data
© [OpenStreetMap](https://www.openstreetmap.org/copyright) contributors; satellite imagery
© Esri, Maxar, Earthstar Geographics and the GIS User Community (Esri's
[terms](https://www.esri.com/en-us/legal/terms/full-master-agreement): free for
personal, non-commercial use; a commercial app would need an ArcGIS account/key); aerial
photos from [USGS The National Map](https://www.usgs.gov/programs/national-geospatial-program/national-map) (public domain).
