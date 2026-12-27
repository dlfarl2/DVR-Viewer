# DVR Viewer

DVR Viewer plays the recordings on the SD card of a **Teswell vehicle DVR** (mobile DVR /
MDVR) on a Mac, Windows PC, Linux computer or Android phone, without the manufacturer's
Windows-only player. Insert the card, pick a day and time, and watch each camera on its
own or all of them side by side, with sound and the vehicle's route on a map. Clips can be
exported as ordinary video files.

**DVR Viewer only reads the card. Nothing on the card is ever changed.**

> DVR Viewer is an independent project. It isn't made, endorsed or supported by Teswell.
> Developers: see [docs/DEVELOPING.md](docs/DEVELOPING.md).

## Contents

- [Features](#features)
- [Which cards work](#which-cards-work)
- [Download](#download)
- [Installing](#installing): [Mac](#mac) · [Windows](#windows) · [Linux](#linux) · [Android](#android)
- [Using DVR Viewer](#using-dvr-viewer)
- [Exporting video](#exporting-video)
- [Updates](#updates)
- [Privacy](#privacy)
- [Troubleshooting](#troubleshooting)
- [Reporting a problem](#reporting-a-problem)
- [Credits](#credits)

## Features

- **Calendar:** the recordings on the card by day, shaded by how much driving each day had.
  Each day shows a 24-hour strip and its **drives** (each from turning the ignition on to turning it off).
- **Search:** when the vehicle was at a place (an address, a business, a town or a road),
  or its drives, stops, or times above a speed, by date and time of day.
- **Cameras:** each one on its own, or all side by side in sync, with the recorded date and
  time on screen.
- **Sound:** recorded with the cameras; when more than one camera has sound, choose which
  to hear.
- **Seek bar:** the vehicle's speed drawn behind it and **hard braking** and **sharp turns**
  marked; previous/next recording, automatic continue to the next recording, full screen.
- **Playback speed:** ½×, 1×, 2× or 4×.
- **GPS map:** the route of the drive, with an arrow that follows playback and the speed
  (and the number of GPS satellites in use) shown on the video. Click the route to jump to that moment. View the whole drive, the
  recording playing, or close up. Street map, satellite, satellite with roads and names, or
  US aerial photos. On a computer the map can also open in its own window.
- **DVR clock correction:** DVRs often record in UTC or have a clock that's a little off.
  DVR Viewer can show the times in your own time zone and correct the offset.
- **Export:**
  - a clip, from any start to any end time, as a video file per camera;
  - several clips joined into one video, with chapter markers;
  - all cameras in **one video** in a grid, optionally with the date, time and speed and
    the map burned into the picture.
- **Routes without video:** the DVR also keeps a log of where the vehicle went, which lasts
  months longer than the video. Drives whose video has been recorded over still show on the
  calendar and the map, and can be searched.
- **DVR health:** problems the DVR itself recorded (a camera with no signal, a low-voltage
  alarm, a storage failure and so on) and its own log, in plain words, sortable and
  searchable.
- **Card images:** a copy of a card saved as a file opens just like the card itself.

## Which cards work

DVR Viewer reads cards written by Teswell MDVRs that store video in Teswell's own format.
On a computer, such a card shows a small FAT32 partition (often called "NO NAME") and the
rest of the card appears empty or unallocated. The recordings are stored in that area.
Cards with up to 4 cameras, sound and GPS are supported, with H.264 or H.265 video (the
DVR's **Code Fmt** setting). H.265 plays where the computer or phone has a decoder for it:
Macs do, most phones and many Windows PCs do (Windows may need an extension, see
[Troubleshooting](#troubleshooting)), Linux is less certain. Where it can't play, DVR Viewer
says so.

If your card isn't recognized, please [report it](#reporting-a-problem).

> ⚠️ When you insert the card, your computer may offer to **format**, **initialize** or
> **repair** it. Always choose **Cancel / Ignore**. Formatting erases the recordings.

## Download

Download from the [Releases](../../releases) page. Take the newest release that isn't
marked *Pre-release*, unless you want to try a test version:

| Computer | File |
|---|---|
| Mac (Apple Silicon or Intel, macOS 11 or newer) | `DVR-Viewer-<version>-mac.dmg` |
| Windows 10 or 11 (64-bit) | `DVR-Viewer-<version>-windows-setup.exe` |
| Ubuntu, Debian, Linux Mint, Pop!_OS | `dvr-viewer_<version>_amd64.deb` (Intel/AMD) or `_arm64.deb` (ARM) |
| Fedora | `dvr-viewer-<version>.x86_64.rpm` (Intel/AMD) or `.aarch64.rpm` (ARM) |
| Android 10 or newer | `DVR-Viewer-<version>-android.apk` |

Version numbers: versions before 1.0 (0.1.0, 0.2.0, …) are early versions: they work, but
things may still change. 1.0.0 will be the first finished version. After that, the first
number goes up when an update changes something you rely on (for example, an older system
is no longer supported), the second for new features, and the third for fixes. A version
like `0.2.0-beta.1` (beta) or `0.2.0-rc.1` (release candidate) is a test version of what
will become 0.2.0, and is marked *Pre-release*: you only get it if you choose to include
test versions in **Settings → Updates**.

## Installing

### Mac

1. Open the `.dmg` file and drag **DVR Viewer** onto the **Applications** folder.
2. Open DVR Viewer from Applications. DVR Viewer isn't signed by Apple, so the first time,
   macOS says it can't check it for malicious software. Click **Done**.
3. Open **System Settings → Privacy & Security**, scroll down to the message about
   DVR Viewer, click **Open Anyway** and enter your password.

From then on it opens normally.

### Windows

1. Run the `-setup.exe` file. DVR Viewer isn't signed by Microsoft, so Windows SmartScreen
   may say *"Windows protected your PC"*: click **More info**, then **Run anyway**.
2. Follow the installer. It adds DVR Viewer to the Start menu (and, if you like, the
   desktop). Uninstall it from **Settings → Apps**.

DVR Viewer uses Microsoft Edge WebView2, which is part of Windows 11 and up-to-date
Windows 10. If it's missing, the installer offers Microsoft's download page.

### Linux

**Ubuntu, Debian, Linux Mint, Pop!_OS** (Ubuntu 22.04 / Debian 12 or newer):

```sh
sudo apt install ./dvr-viewer_<version>_amd64.deb
```

**Fedora** (36 or newer):

```sh
sudo dnf install ./dvr-viewer-<version>.x86_64.rpm
```

Then start DVR Viewer from the applications menu. Installing the package also adds the
DVR Viewer package repository, so later versions arrive with your normal system updates
(see [Updates](#updates)).

### Android

DVR Viewer for Android reads the card through a **USB card reader** connected to the
phone's USB-C port (directly or through a USB-C hub). The phone's own microSD slot, if any,
can't be used: Android doesn't let apps read a card's raw contents there.

1. Download the `.apk` file on the phone and open it.
2. Android asks to allow installing apps from your browser or file manager: allow it,
   then tap **Install**.
3. Connect the card reader with the card in it. Android asks whether DVR Viewer may use
   the USB device: tap **OK**.

Exported videos are saved in **Downloads → DVR Viewer**.

On a phone the app has two screens. **Browse** shows the calendar, search and the day's
drives; tap a recording to open **Watch**, which has the video, its controls, **Mark start /
Mark end** and **Export clip**, and the map below them. The calendar button at the top left
(or the Back button) returns to Browse where you left it. Turn the phone sideways while
watching and the video fills the screen: the controls fade during playback and a tap brings
them back. The map moves with two fingers, so one finger can scroll the page.

## Using DVR Viewer

### Opening the card

Insert the card (in the computer's card slot or a USB card reader) and press
**Search for SD card**. Reading a card's raw contents needs administrator permission, so
the computer asks first:

- **Mac:** a password dialog. Enter your Mac password.
- **Windows:** *"Do you want to allow this app to make changes to your device?"* Choose
  **Yes**. Because DVR Viewer isn't signed, the prompt shows *Unknown publisher*.
- **Linux:** your desktop's password prompt.

The permission is only used to open the card for reading.

To open a **card image** instead, use **Open card image file…** in the same dialog
(**File → Open SD Card / Image…**, or Ctrl+O / ⌘O).

### Watching

- The buttons at the top right are **DVR health** (the pulse line; an orange dot means
  there's a problem you haven't dismissed, see [DVR health](#dvr-health)) and **Settings**
  (the gear). While DVR Viewer is reading the card's GPS positions, a ring next to them
  shows how far it has got (see [Searching](#searching)). Point at a button to see its name. The card button next to the card's name opens a
  different card or card image.
- The panel on the left has two tabs. **Calendar** shows a month at a time, days shaded
  by how much driving they had, opening on the latest day. Click a day for a 24-hour
  strip and the day's drives (back-to-back recordings). Each block on the strip is a
  drive; the one playing is orange. Click a block to play from that moment, a drive to
  play it from the start, or a drive's arrow to see its recordings. Days with a dashed
  outline only have **routes without video** (see below). **Search** is described
  [below](#searching).
- A drive shows when the power was cut while driving (the DVR kept recording on its
  battery for a moment, then lost power) and when it was switched off. Recordings the DVR
  made because of an alarm (an alarm input, the G-sensor, a speed limit or motion) are
  marked **Alarm**, also when the power was cut during one (as long as the DVR's log still
  has it).
  Recordings the DVR has locked, so it won't record over them (an alarm's video, if the DVR
  is set to lock it), have a lock (🔒), and a drive's summary says how many it has.
- Recordings marked *no data* were listed by the DVR but have since been recorded over;
  playback skips them.
- **Multi-view** (the default) shows the cameras together; **Camera 1–4** show one camera.
  To leave some cameras out of Multi-view, uncheck them under **Cameras together** in
  **Layout ▾**, next to Multi-view. Click a camera's
  label to switch to it alone at the same moment.
- **Layout ▾** (or L) arranges the cameras the same ways as export: a grid, one camera large
  with the others beside or below it, or picture in picture. When the map is on, each
  layout comes with the map **beside** the cameras, as a **tile** among them, or (where it
  fits) in the **corner** of the large camera. Click a small camera to make it the large one.
  On a phone held upright (or any tall window) the
  map beside goes below the video and only the layouts that suit a tall screen are offered;
  upright and sideways each remember their own choice.
- **Export starts from what you're watching** (cameras, layout, large camera and map), and
  you can still change it there without changing the view. The map beside the video becomes
  a column on the right of the exported picture.
- **Sound** (🔊, or M) turns the sound on and off. The recorder takes sound in through each
  camera's connection, so it comes from a camera with a microphone (or one wired in with
  it). When more than one camera has sound, a choice next to the button picks which to
  hear (remembered); otherwise the camera shown alone plays its own, or the first camera
  with sound plays. **DVR health** shows which cameras record sound.
- **1× (playback speed)**, next to the sound button, plays at ½×, 2× or 4×. Sound plays
  only at 1×.
- **Settings → Cameras to show** hides cameras that aren't connected.
- The panel icon in the top bar, **Recordings** (or R), hides the panel on the left to give the video and map more room.
- Full screen: the ⛶ button, double-click the video, or F. The map stays visible in full screen.
- Keys: Space play/pause · ←/→ back/forward 10 s · ↑/↓ previous/next recording ·
  1–4 camera · A Multi-view · L layout · R recordings panel · M sound · F full screen ·
  G map · I/O mark start/end · S add to selection · E export · / search · ? all shortcuts
  (also under **Help → Keyboard Shortcuts** in the desktop apps).

### Speed and driving events

When a recording has GPS, the vehicle's speed is drawn as a faint curve behind the progress
bar, and **hard braking** (▼) and **sharp turns** (◆) are marked on it. Point at a mark for
the speeds and how hard it was (in g); click it to play from 5 seconds before. Braking is
measured by the DVR's G-sensor (or, when a recording has no G-sensor readings, worked out
from the GPS speed); turns are worked out from the GPS speed and direction and checked
against the G-sensor. Both are read once a second, so they are a guide rather than
a measurement: very short jolts (a pothole, say) don't show.

Where the GPS had no fix (often for the first few minutes after the vehicle starts) the DVR
still writes a position, the last one it had, with a speed of 0. DVR Viewer leaves those
out and shows **no GPS fix** instead of a speed; the speed curve has a gap there. When a whole
recording has just one position, the map waits until DVR Viewer has read the DVR's log (up
to a few minutes after opening a card for the first time), which tells a parked vehicle from
a GPS without a fix. The DVR's
speed also lags at stops: it can keep showing 40 km/h or more for 10 seconds or so after the
vehicle has stopped at a light. There DVR Viewer works the speed out from the positions
instead.

Next to the speed, the satellite icon shows how many GPS satellites were in use. It's
orange below 5, when the fix is easily lost, and 0 means no fix. The count comes from the
DVR's location log (see [Routes without video](#routes-without-video)), which the DVR writes
every few seconds to every 30 seconds, so it's the latest count logged, not a new reading
each second. It appears once DVR Viewer has read that log after opening the card, and it's
left out when nothing was logged in the 30 seconds before. The map in its own window shows
it too.

**Settings → Driving events** sets how sensitive each is, hard braking and sharp turns
separately: *Only the hardest*, *Normal* (the default), *Any noticeable* or *Off*. The
setting applies to the progress bar and to Search. Search's **Driving events** filter has
one **Sensitivity** choice that sets both; it shows *Custom (see Settings)* when they
differ. How hard counts as hard, in g (1 g is the pull of gravity):

| Sensitivity | Hard braking (G-sensor) | Hard braking (GPS only) | Sharp turns |
|---|---|---|---|
| Only the hardest | 0.42 g | 0.40 g | 0.50 g |
| Normal | 0.35 g | 0.30 g | 0.40 g |
| Any noticeable | 0.30 g | 0.22 g | 0.30 g |

Below about 9 mph (15 km/h) nothing counts.

### Routes without video

The DVR keeps two records on the card: the video, which is recorded over when the card
fills up (after a few weeks), and a log of where the vehicle went, which lasts months
longer. DVR Viewer reads that log in the background after opening a card. Drives whose
video is gone then appear on the calendar (days with a dashed outline) and in the day's
list, marked *Route only*. Clicking one shows its route on a map, with a replay at 4×, 16×
or 64×. Search finds places in these routes too.

### DVR health

**DVR health** (the pulse button at the top) shows what the DVR itself recorded:

- **Problems:** for example a camera with no video signal, a GPS antenna that isn't
  connected, a low-voltage alarm (often the
  DVR's low-voltage setting is simply too high), a storage fault (usually an empty second
  card slot) or a cellular (4G) module that never connects. Serious entries in the DVR's log get a
  card of their own too: storage failures, system errors, the DVR restarting itself, alarm
  inputs set off and failed software updates. **Dismiss** hides a problem you've dealt
  with (and clears the orange dot); **Show … dismissed** lists them again, and **Bring back**
  restores one.
- **Facts:** the typical number of GPS satellites, how often the speed alarm was on, the cameras'
  resolution, the frame rate and which cameras record sound.
- **The DVR's log** in plain words: start-ups, recordings, signal lost and found, and so on,
  with filters for problems and start-ups. Click a column heading to sort by it, pick an
  event or detail from the drop-downs under the headings, or search the log. Where a
  recording on the card covers an entry's moment, its ▶ button plays from 5 seconds before.
  **Export log (.csv)** saves what is shown as a spreadsheet.

### The map

**Map** (or G) turns the map on and off; it shows the route, with an arrow at the vehicle's
position that follows playback. The part already played is darker; the rest of the drive's route is drawn
faintly around it (click a faint part to play that recording from there), and where the GPS
had no fix a dashed line joins the gap. Hard braking and sharp turns are marked where they
happened; click one to play from 5 seconds before. The speed appears next to the time on
the video. **Open in Google Maps** shows the current spot there.

Under the map, choose what it shows (remembered): **Drive**, the whole drive; **Recording**,
the recording playing (refitted when the next one starts); or **Close**, street level around
the arrow, zooming out a step on faster roads. Dragging or zooming the map yourself pauses
that; **Re-center** brings it back.

**The map in its own window** (the ↗ button next to **Map**; not in the Android app) opens
the map in your web browser, for a second screen or to keep the video large. It shows the
same route and follows playback, and clicking its route jumps the video there. It has the
same Drive / Recording / Close choice, set on its own (say the whole drive on a second
screen, close up in DVR Viewer). It uses the map type chosen in DVR Viewer. The window only shows the map: the link that opens it works
once, and the window can't reach anything else in DVR Viewer. If DVR Viewer closes, the
window says so; open it again from DVR Viewer.

The layer button at the top right of the map (or **Settings → Map**) switches between:

- **Street map** (OpenStreetMap)
- **Satellite** (Esri World Imagery, worldwide)
- **Satellite with roads and names** (Esri)
- **Aerial photos** (USGS, United States only)
- **Custom** tile address, for another map service

The map background needs an internet connection; without one, the route is drawn on a
plain background. Everything else works offline, apart from looking up place names in
[Search](#searching). **Settings → Language and units** also switches between miles and mph and
kilometers and km/h; the default follows your device's region.

### Searching

The **Search** tab (or the / key):

- **A place:** type an address, a business, a kind of place ("gas station"), a town, a ZIP
  code or a road, and press Enter. If several places match, each is listed with how often
  the vehicle was there. A town or other area finds every time the vehicle was inside it;
  a road, every time it drove along or crossed it. Names are looked up with
  [OpenStreetMap](https://www.openstreetmap.org/copyright)'s search, so this needs an internet
  connection.
- **Pick on map:** click a spot on the vehicle's routes (works offline).
- **No place:** pressing Search lists the drives, narrowed by the filters.
- **Within** sets how close counts (300 ft / 100 m by default). **Filters** narrow it down by
  dates, time of day, only where it stopped (with no place: the stops of a minute or more),
  or speed over a value (with no place: every time it went faster). **Driving events** finds
  hard braking and sharp turns (with a place: only those near it), at the sensitivity chosen
  there or in Settings.
- Click a result to play it from 10 seconds before arrival; the visit is marked in orange on
  the progress bar and the map. **Clear** (or emptying the box) clears the results.

After a card opens, DVR Viewer reads the GPS positions of all its recordings in the
background (a few minutes for a large card; the ring by the top-bar buttons shows how far it
has got). Everything keeps working meanwhile, and the drive you are watching is read first.
What it read is saved on your device, as is the DVR's own location log, so the next time
only new recordings are read; **Settings → Saved data** removes it.

### Language

DVR Viewer is available in English, Spanish, French, German, Portuguese (Brazil), Russian,
Chinese (Simplified and Traditional) and Japanese. It uses your device's language when it's
one of these, and English otherwise. To choose another, open **Settings → Language and units**;
the change is immediate. Dates follow the language too.

The translations other than English haven't all been checked by native speakers yet. If you
spot a mistake, please [report it](#reporting-a-problem). Text drawn into exported videos
(date, time and speed) and exported file names stay the same in every language.

### Correcting the DVR's clock

Times are shown as the DVR's clock recorded them. Many DVRs keep their clock in UTC
(universal time), and some drift. In **Settings → DVR clock**:

- Check **The DVR's clock is set to UTC** to show times in your computer's time zone
  (daylight saving time is handled automatically).
- Add an adjustment (+/− hours, minutes, seconds) if the clock is also off. Or let
  DVR Viewer work it out: open a recording, and when you know the real time at that moment
  (for example from a clock visible in the video), type it in and press **Set**.

The corrected times are used everywhere: the calendar, the clock on the video, the
map, exports and exported file names.

## Exporting video

### A clip

1. While watching, press **Mark start** (I) and **Mark end** (O) at the moments you want,
   then **Export clip…** (E). Without marks, the whole recording is used. You can also type
   the start and end times in the dialog. A clip can run across several recordings, up to
   4 hours.
2. On the left, check the cameras you want and whether to **Include sound**. Each camera's
   file gets that camera's own sound; a camera without sound, or a video with the cameras
   side by side, gets the sound you're listening to.
3. On the right, choose what to **Add to the picture** (the date, time and speed, and the
   map) and, with several cameras, **Separate files** or **Side by side in one video**.
   The **Result** box shows what you'll get: original files copied as recorded, or a
   re-encoded `.mp4` when anything is drawn in or the cameras are combined.
4. The line next to **Export** sums it up, for example *2 files · 4:49 · .mov · original
   quality*. Press **Export**. When it's done, a Save dialog asks where to put the file (a
   folder picker when there are several files).

Original files are copied exactly as recorded (no quality loss), so they're quick.

### Several clips joined into one video

1. Click **Select** above the calendar (or Ctrl/⌘-click a recording) and check the
   recordings you want, on as many days as you like. Shift-click selects a range; the boxes
   next to a day and a drive select the whole day or drive.
2. To add just part of a recording: while it plays, **Mark start** / **Mark end**, then
   **+ Add to selection** (S).
3. Press **Export…** in the bar under the calendar. The dialog lists the clips in time order;
   remove any you don't want with ×. **Add a chapter marker for each clip** lets QuickTime
   and VLC jump between them.

Clips are joined in time order, up to 4 hours in total, with sound and picture in step at
every join.

### Time, speed and map in the picture; cameras side by side

- **Add to the picture → Date, time and speed** draws them in (using your clock correction
  and mph/km/h setting).
- **Map** draws the route and a moving arrow, using the map layer you chose. Where it
  goes is part of the **Layout** (below).
- With several cameras, **Separate files** gives each camera its own video, each with the
  time, speed and map you chose; **Side by side in one video** puts them in one video, in
  sync, in one of these layouts:
  - **Grid** (or **Side by side** for two cameras): all the same size;
  - **Stacked** (two cameras): one above the other;
  - **Large + side**: one camera large, the others in a column on the right, and the date,
    time and speed in a band underneath (1920×1080; without the date and time, a wider
    1920×810 picture with no band);
  - **Large + bottom**: one camera large, the others in a row underneath (1920×1440);
  - **Picture in picture**: one camera full size, the others small along its bottom edge.

  Choose which camera is large with **Large camera**.
- **Layout** shows a picture of each arrangement, the map's position included (blue: the
  large camera, gray: the others, green: the map), and a sentence describes the chosen
  one. With one camera, or separate files, the choice is **Map in corner** or **Map on
  the right**; with **Large + side** and **Large + bottom**, the map can be one of the small
  tiles or in the corner of the large camera. With every layout the map can also be a column
  **on the right** of the whole picture, as when watching (four cameras 2×2, or one camera,
  with the map on the right make a 1920×720 video).

This re-encodes the video, so it takes longer than a normal export. Choose its
**Quality** and **Size**:

| Quality | About | Use |
|---|---|---|
| High | 120 MB per minute at 1080p | keeping or editing |
| Standard | 60 MB per minute at 1080p | most uses |
| Low | 25 MB per minute at 1080p | email or messages |

| Size | Picture |
|---|---|
| Full detail | each camera at its full 1080p, up to 3840×2160 (4K) for 3–4 cameras: larger files, slower to make, and some older phones and TVs can't play 4K |
| 1080p | 1920×1080 (each camera smaller when there are several) |
| 720p | 1280×720 |

The dialog shows the expected file size before you export.

### Smaller files

A normal export copies the recorded video exactly: best quality, and the size the DVR
recorded. To share a clip more easily, check **Save space (re-encode)** (needs ffmpeg) and
choose a **Quality** (High ≈ 80%, Standard ≈ half, Low ≈ a third of the normal size) and
**Size** (original, or 720p for even smaller files). Re-encoding takes about as long as
the clip, or longer, and loses some detail.

Clips of H.265 recordings are H.265 too, which some older devices and programs can't open.
**Save space**, or putting the cameras side by side, makes H.264 video that plays almost
anywhere. Recordings made before and after the DVR's **Code Fmt** setting was changed can't
be joined into one file per camera; export them separately.

### File types and ffmpeg

- **.mov** (QuickTime) is always available. It plays in QuickTime Player, VLC and Windows'
  Media Player, and opens in iMovie, Final Cut, Premiere, DaVinci Resolve and others.
- **.mp4**, **chapter markers**, **all cameras in one video** and **re-encoding to save
  space** need the free
  [ffmpeg](https://ffmpeg.org) tool. Install it, then restart DVR Viewer:
  - **Mac:** with [Homebrew](https://brew.sh): `brew install ffmpeg`
  - **Windows:** in PowerShell or Command Prompt: `winget install --id Gyan.FFmpeg -e`
  - **Linux:** `sudo apt install ffmpeg` (Ubuntu, Debian, Mint) or `sudo dnf install ffmpeg`
    (Fedora, with [RPM Fusion](https://rpmfusion.org) enabled)
  - **Android:** not needed; the phone app exports .mov files.

### Making a card image (optional)

A card image is a copy of the whole card in a file, for keeping recordings after the card
goes back in the DVR, or for viewing them on a computer without a card reader. It takes as
much disk space as the card's size.

- **Mac:** find the card's disk number with `diskutil list` (for example `disk4`), then:
  ```sh
  sudo dd if=/dev/rdisk4 of=$HOME/dvr-card.img bs=4m status=progress
  ```
- **Linux:** find the card with `lsblk` (for example `/dev/sdb` or `/dev/mmcblk0`), then:
  ```sh
  sudo dd if=/dev/sdb of=$HOME/dvr-card.img bs=4M status=progress
  ```
- **Windows:** use a disk imaging tool that copies the whole device, such as
  [Win32 Disk Imager](https://sourceforge.net/projects/win32diskimager/) (**Read**, with
  *Read Only Allocated Partitions* turned off).

Double-check the disk name: `dd` copies from `if=` to `of=`, so mixing them up overwrites the
card. Open the image with **Open card image file…**.

## Updates

DVR Viewer checks for a newer version when it starts and once a day. If there is one, a
banner offers to install it (**Install**, **Later** or **Skip this version**). Updates are
downloaded from the [Releases](../../releases) page and checked against DVR Viewer's signature before installing.

- **Settings → Updates** turns automatic checking off, checks now, or includes test
  (pre-release) versions.
- **Linux:** updates also arrive through your system's normal updates (Software Updater,
  GNOME Software, `sudo apt upgrade` / `sudo dnf upgrade`). Packages of test versions
  follow the test channel; to switch, change `stable` / `testing` in
  `/etc/apt/sources.list.d/dvr-viewer.sources` or `/etc/yum.repos.d/dvr-viewer.repo`.
- **Android:** the banner's **Download** button opens the Releases page; install the new
  `.apk` over the old one.

## Privacy

DVR Viewer runs entirely on your device. It doesn't collect, upload or share your
recordings or anything else. It connects to the internet only to:

- load map backgrounds from the map service you chose (OpenStreetMap, Esri or USGS);
- look up place names you type in Search, with OpenStreetMap's search and map data services
  (the words you type and the rough area the vehicle drove in are sent, never the route or
  the recordings);
- check DVR Viewer's GitHub page for updates (if turned on).

The viewer inside the app is only reachable from your own computer.

## Troubleshooting

- **The card isn't found:** make sure it's fully inserted and shows up in Finder / File
  Explorer / Files (the small "NO NAME" part), then press **Search for SD card** again. On
  Windows in a virtual machine, connect a USB card reader to the virtual machine; a Mac's
  built-in card slot usually can't be passed through.
- **Windows offers to format or scan the card:** always **Cancel**.
- **No map background:** check the internet connection, or try another map layer.
- **The window is blank on Linux:** start it from a terminal with
  `WEBKIT_DISABLE_COMPOSITING_MODE=1 dvr-viewer`.
- **"This recording is H.265 video, which this device can't play":** on Windows, try installing
  **HEVC Video Extensions** from the Microsoft Store, then restart DVR Viewer (the PC's
  graphics hardware has to support H.265 too; a virtual machine's often doesn't). Otherwise,
  export a clip with
  **Save space (re-encode)** checked (needs ffmpeg), open the card on another device, or set
  the DVR's **Code Fmt** to H.264 for new recordings.
- **.mp4 isn't offered:** install ffmpeg (above) and restart DVR Viewer.
- **Log file**, useful when reporting a problem:
  - Mac: `~/Library/Caches/DVR Viewer/dvrviewer.log`
  - Windows: `%LOCALAPPDATA%\DVR Viewer\dvrviewer.log`
  - Linux: `~/.cache/DVR Viewer/dvrviewer.log`

## Reporting a problem

Open an [issue](../../issues) with your computer or phone and its system version, the
DVR Viewer version (**DVR Viewer → About** on a Mac, **Help → About DVR Viewer** on
Windows and Linux, or **Settings → Updates**), what happened, and the log file. Please don't attach videos or the log if
they show anything private.

## Credits

DVR Viewer uses:

- [Wails](https://wails.io) for the desktop app window (MIT License)
- [JMuxer](https://github.com/samirkumardas/jmuxer) for video playback (MIT License)
- [Leaflet](https://leafletjs.com) for maps (BSD 2-Clause License)
- [OpenStreetMap](https://www.openstreetmap.org/copyright) place names and road data for Search, via its Nominatim and Overpass services (© OpenStreetMap contributors, Open Database License)
- [Noto Sans](https://github.com/google/fonts) Chinese and Japanese fonts, cut down to the characters DVR Viewer uses (SIL Open Font License)
- Map data © [OpenStreetMap](https://www.openstreetmap.org/copyright) contributors
- Satellite imagery © Esri, Maxar, Earthstar Geographics and the GIS User Community
- Aerial photos: [USGS The National Map](https://www.usgs.gov/programs/national-geospatial-program/national-map) (public domain)
- [ffmpeg](https://ffmpeg.org), if you install it, for .mp4 and combined videos

## License

DVR Viewer is free for anyone to use for any purpose, and is in the public domain (see
[LICENSE](LICENSE), the [Unlicense](https://unlicense.org)). It comes with **no warranty**:
use it at your own risk. The components listed above keep their own licenses; their
notices are included with each download.
