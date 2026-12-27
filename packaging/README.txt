DVR Viewer 1.1
==============

Plays the recordings on a Teswell vehicle DVR's SD card in your web browser
(Safari, Chrome, Edge or Firefox). Viewing only - nothing is ever written to the card.

Features
- Recordings listed by day and time (newest first), with the length of each one
- Each camera viewed on its own (Camera 1-4 buttons), with the recorded date/time on screen
- Multi-view (the default; button or A): the cameras together, kept in sync; the label on a
  camera switches to it alone at the same moment
- Language: English, Spanish, French, German, Portuguese (Brazil), Russian, Chinese
  (Simplified and Traditional) and Japanese; follows the device, or choose in Settings ->
  Language and units.
- Layout button (or L): which cameras to show together (untick some to leave them out), and a grid, one camera large with the others beside or below it, or
  picture in picture; click a small camera to make it the large one. With the map on, each
  layout has the map beside the cameras (below them in a tall window) or in the corner of
  the large camera; it stays visible in full screen. Export starts from the layout you're
  watching.
- Sound from the recorder's microphone (it's stored with Camera 1; plays with any camera)
- Seek bar with the speed drawn behind it and hard braking / sharp turns marked (see
  "Driving events" below), previous/next recording, and automatic continue to the next
  recording
- Playback speed: the "1x" button next to the sound button plays at 1/2x, 2x or 4x
- Top right: DVR health (the pulse-line button; an orange dot means there's something
  worth checking, see "DVR health" below) and Settings (the gear). Point at a button to
  see its name. The card button next to the card's name opens a different card or image.
- Settings > Cameras to show hides cameras that aren't connected (remembered by the browser)
- Routes without video: drives whose video has been recorded over, from the DVR's own log
  of where the vehicle went (see "Routes without video" below)
- Drives show when the power was cut while driving, and when the DVR was switched off;
  recordings the DVR made because of an alarm are marked "Alarm"
- Full screen player (button next to the sound button, double-click the video, or F);
  the controls fade during playback and come back when you move the mouse or tap
- GPS map: the "Map" button (or G) shows the vehicle's route for the recording, with an arrow
  that follows playback; tap/click the route to jump there. The speed is shown next to the
  time on the video. "Open in Google Maps" opens the current spot. (See "Map" below.)
- Export clips to video files (see "Exporting clips" below)
- Keys: Space play/pause, Left/Right back/forward 10 s, Up/Down previous/next recording,
  1-4 switch camera, A Multi-view, L layout, R recordings panel, M sound on/off,
  F full screen, G map, I / O mark start / end, S add to selection, E export, / search,
  ? all shortcuts (also Help > Keyboard Shortcuts in the desktop apps)

Times are shown as the DVR's clock recorded them unless you correct them in Settings > DVR
clock (see "DVR clock" below).


Mac app
-------
There's also an installable Mac app (DVR Viewer.app, in a .dmg file) that shows the viewer
in its own window, asks for your password in a normal Mac dialog when reading the card,
and saves exports with a normal Save dialog. See "Read Me.txt" in the .dmg.

Windows app
-----------
There's also a Windows installer (DVR-Viewer-...-setup.exe) for an app with its own
window, which asks Windows' permission only when reading the card and saves exports with a
normal Save dialog. The installer can show its read-me at the end.

Linux app
---------
There are also .deb (Ubuntu, Debian, Mint) and .rpm (Fedora) packages of an app with its
own window, which asks for your password only when reading the card.

Mac (this folder)
-----------------
1. Insert the SD card (or skip this to open a card image - see below).
2. Double-click "Start DVR Viewer.command". A Terminal window opens; type your Mac password
   (it won't show while typing) and press Return. Your browser opens the viewer.
   - If macOS says the file can't be opened because it's from an unidentified developer:
     right-click (or Control-click) "Start DVR Viewer.command" > Open > Open. You only
     need to do this once. (Or allow it in System Settings > Privacy & Security.)
3. Leave the Terminal window open while viewing. Press Ctrl+C there (or close it) to quit.

Windows
-------
Double-click "Start DVR Viewer (Windows).bat" and click Yes when Windows asks for
administrator permission (needed to read the SD card). If Windows SmartScreen warns,
choose "More info" > "Run anyway". If Windows offers to format or fix the card: Cancel.

Linux
-----
sudo ./dvrviewer-linux        (or dvrviewer-linux-arm64 on ARM)

DVR clock
---------
Many DVRs keep their clock in UTC (universal time) rather than local time, and some drift.
In Settings > DVR clock:
- Tick "The DVR's clock is set to UTC" to show all times in this computer's/phone's time
  zone; daylight saving time is handled automatically.
- Add an extra adjustment (hours/minutes/seconds, + or -) if the DVR's clock is also off,
  or let DVR Viewer work it out: open a recording, and when you know the real time at that
  moment (e.g. from a clock visible in the video), type it in and press Set.
The corrected times are used everywhere: the calendar and its days, the clock on the
video, the map, and the Export dialog and exported file names.

Map
---
The DVR records the vehicle's GPS position, speed and heading with the video. The map
background comes over the internet, so it needs a connection; without one you still see
the route on a blank background. Everything else works offline. The part already played
is darker, the rest of the drive faint (dashed where the GPS had no fix), and hard braking
and sharp turns are marked (click one to play from 5 seconds before). Under the map choose
Drive (the whole drive), Recording (the one playing) or Close (street level round the
arrow, zooming out on faster roads); moving the map yourself pauses that, and Re-centre
brings it back.

The arrow button next to "Map" opens the map in its own browser window (for a second
screen). It follows playback with its own Drive / Recording / Close choice, and clicking
its route jumps the video there. It only shows
the map: its link works once and can't reach anything else in DVR Viewer.

Map layers: the layer button at the top right of the map (or Settings > Map) switches
between:
  - Street map (OpenStreetMap)
  - Satellite (Esri World Imagery, worldwide)
  - Satellite with roads and names (Esri)
  - Aerial photos (USGS, US only; US government photos, not as detailed when zoomed in)
  - Custom tile address (for another map service)
Exported videos that include the map use the same layer. Settings also switches between
miles and mph and kilometres and km/h (the default follows your device's region).

Driving events
--------------
When a recording has GPS, the speed is drawn faintly behind the progress bar, with hard
braking (triangle) and sharp turns (diamond) marked. Point at a mark for the speeds and
how hard it was (in g); click it to play from 5 seconds before. Braking is measured by the
DVR's G-sensor; turns come from the GPS speed and direction, checked against the G-sensor.
Both are read once a second, so they're a guide, not a measurement. Where the GPS had no
fix (often for the first minutes after starting) the video shows "no GPS fix" instead of
a speed.
Settings > Driving events sets how sensitive each is (Only the strongest, Normal, Anything
noticeable, Off), for the progress bar and for Search.

Routes without video
--------------------
The video is recorded over when the card fills up, but the DVR also keeps a log of where
the vehicle went that lasts months longer. DVR Viewer reads it in the background. Drives
whose video is gone appear on the calendar (days with a dashed outline) and in the day's
list as "Route only"; click one to see its route on a map with a replay (4x, 16x or 64x).
Search finds places in them too.

DVR health
----------
The DVR health button shows problems the DVR itself recorded (a camera with no signal,
a GPS antenna that isn't connected,
a low-voltage alarm, a storage fault, a mobile module that never connects), a few facts
(GPS reception, speed alarms, the cameras' resolution and frame rate), and the DVR's own
log in plain words: click a heading to sort, use the drop-downs or the search box to
filter, and the play button on an entry plays the recording at that moment (when the card
still has it). "Export log (.csv)" saves what is shown as a spreadsheet.

Finding a place (Search)
------------------------
The Search tab (beside Calendar, or the / key) finds when the vehicle was at a
place:
  - Type a place, address or kind of place ("Kroger on Main Street", "gas station") and
    press Enter. If several places match, each is listed with how often the vehicle was
    there. Names are looked up with OpenStreetMap's search service, so this needs an
    internet connection. What's sent is the words you type and the general area the
    vehicle drove in (so nearby places come first), never the route or the recordings.
    A town, county, ZIP code or other area finds every time the vehicle was inside it,
    not just near its centre; a road ("Main Street", "I-81") finds every time it drove
    along or crossed it.
  - Or press "Pick on map" and click a spot on the vehicle's routes (works offline).
  - "Within" sets how close counts (100 m / 300 ft by default). Filters narrow it down by
    dates, time of day, only where it stopped, or speed over a value. With no place,
    Search lists the drives (narrowed by the dates and time of day you choose), or with
    "Only where it stopped" the stops of a minute or more, or with a speed every time it
    went faster. "Driving events" finds hard braking and sharp turns (with a place: only
    those near it).
Click a result to play it from 10 seconds before arrival; the visit is marked in orange
on the progress bar and the map.

After a card opens, DVR Viewer reads the GPS positions of all its recordings in the
background (a few minutes for a large card; a ring by the top-bar buttons shows progress),
the drive being watched first; everything else keeps working meanwhile, and search results
cover what has been read so far. What was read is saved on this computer (with the DVR's
own location log), so next time only new recordings are read. Settings > Saved data
shows its size and removes it.

Exporting clips
---------------
1. While watching, press "Mark start" (or I) and "Mark end" (or O) at the moments you
   want, then "Export clip..." (or E). Without marks, the whole current recording is used.
   You can also type the start and end times in the dialog. A clip can run across several
   recordings, up to 4 hours.
2. On the left, tick the cameras you want and "Include audio" (the recorder's microphone).
3. On the right, choose what to add to the picture and how to lay out several cameras
   (below); with nothing added, each camera is copied as recorded in the file type you
   choose. The line next to Export shows what you'll get. Press Export. Your browser saves the files, usually into
   Downloads. The video is copied exactly as recorded (no quality loss), so it's quick.

Several clips joined into one video
-----------------------------------
"Export clip..." exports one stretch of time (start to end). To join several separate clips
into one video instead:
1. Click "Select" above the calendar (or Cmd/Ctrl-click a recording) and tick the
   recordings you want, on as many days as you like; Shift-click selects a range, and the
   boxes next to a day and a drive select the whole day or drive. Click "Done" to go back to playing recordings.
2. To add just part of a recording: while it plays, Mark start / Mark end, then
   "+ Add to selection" (or S). Recordings with a selected part show a half circle.
3. The bar under the calendar shows how many clips and their total length. Press "Export..."
   there. The dialog lists the clips in time order (remove any with x) instead of start and
   end times; everything else (cameras, audio, one combined video, file type) works as for a
   single clip. "Add a chapter marker for each clip" (needs ffmpeg) lets QuickTime and VLC
   jump between clips.
Clips are joined in time order, up to 4 hours in total, with sound and picture kept in
step at every join.

Time, speed and map in the picture; cameras side by side (needs ffmpeg, below): under
"Add to the picture" tick "Date, time and speed" and/or "Map"; choose where the map goes
in the Layout pictures (green is the map). With several cameras, choose "Separate files" (each camera
its own video, each with the time, speed and map) or "Side by side in one video", in a
layout: Grid, Stacked (2 cameras), Large + side (date/time/speed in a band underneath; without them, a wider 1920x810 picture),
Large + bottom, or Picture in picture, with the large camera of your choice.
This re-encodes the video, so it takes longer than a normal export - up to about the length
of the clip (faster on Macs, which use the built-in video encoder). Choose its Quality
(High about 120 MB per minute, Standard 60, Small 25, at 1080p) and Size (Full detail:
each camera at full 1080p, up to 4K; 1080p; 720p). The dialog shows the expected size.

Smaller files (needs ffmpeg): normal exports copy the recorded video exactly. Tick
"Save space (re-encode)" for smaller files with some loss of detail: Quality High (about
80% of the normal size), Standard (about half) or Small (about a third), and Size original
or 720p.

File types:
- .mov (QuickTime) - always available. Plays in QuickTime Player, VLC and Windows'
  Media Player / Movies & TV, and imports into iMovie, Final Cut, Premiere, etc.
- .mp4 - for phones, websites and messaging apps that insist on MP4. Needs the free
  ffmpeg tool installed (below). Without it, the .mp4 option is greyed out.

Installing ffmpeg (only needed for .mp4 export, combined videos, re-encoding and chapter markers)
-----------------------------------------------
DVR Viewer looks for ffmpeg in its own folder, on the system PATH and in the usual
install locations. After installing, quit and restart DVR Viewer; the Terminal/console
window then says "ffmpeg found at ... MP4 export available".

Mac - with Homebrew (recommended):
  1. If you don't have Homebrew, install it from https://brew.sh (copy the command shown
     there into Terminal and follow the prompts).
  2. In Terminal:  brew install ffmpeg
Mac - without Homebrew:
  Download a ready-made ffmpeg from https://evermeet.cx/ffmpeg (the macOS builds linked
  from ffmpeg.org; on Apple Silicon Macs it runs through Rosetta, which macOS offers to
  install), unzip it, and put the file named "ffmpeg" in the DVR Viewer folder. Then in
  Terminal, in that folder, run once:
    xattr -d com.apple.quarantine ffmpeg ; chmod +x ffmpeg

Windows:
  Open PowerShell or Command Prompt and run:
    winget install --id Gyan.FFmpeg -e
  Or download a build from https://www.gyan.dev/ffmpeg/builds/ ("release essentials"),
  unzip it, and copy bin\ffmpeg.exe into the DVR Viewer folder.

Linux:
  Debian/Ubuntu: sudo apt install ffmpeg      Fedora: sudo dnf install ffmpeg

Opening something other than the inserted card
----------------------------------------------
Click the card button next to the card's name at the top (its tooltip says "Change
source") and enter one of:
- a full image of a card, e.g. made with:
    sudo dd if=/dev/rdisk4 of=$HOME/sdcard.img bs=4m
- a "partial card image" folder: dd copies of parts of a card plus a dvr-manifest.txt
  file listing each piece and the card sector it starts at:
      # <file> <first sector on the card>
      part1.bin 20480000
  Parts of the card not included simply show "no data" in the calendar.
You can also give the path when starting it from Terminal:
    sudo ./dvrviewer-mac-arm64 /path/to/image-or-folder
(Opening an image file or folder doesn't need the password: ./dvrviewer-mac-arm64 /path)

Other options: -port 8765 (change the local web port), -no-browser.
The viewer only listens on this computer (127.0.0.1); it isn't reachable from the network.
The address it opens ends in ?k=... - a secret for this launch that keeps other web pages
and programs out. If you close the tab, copy the full address printed in the terminal.

Credits: video playback in the browser uses JMuxer (MIT License, see jmuxer-LICENSE.txt);
maps use Leaflet (BSD 2-Clause License, see leaflet-LICENSE.txt) and map data
© OpenStreetMap contributors (https://www.openstreetmap.org/copyright); satellite imagery
© Esri, Maxar, Earthstar Geographics and the GIS User Community (for personal,
non-commercial viewing); aerial photos: USGS The National Map (public domain).

Drives and the calendar
-----------------------
The Calendar tab shows the recordings a month at a time, days shaded by how much driving
they had, opening on the latest day. Click a day for its 24-hour strip and its drives:
back-to-back recordings, from setting off to switching off. Each block on the strip is
a drive; the one playing is orange. Click a block to play from that moment. Click a drive to play it from its start (recordings with
no data are skipped), or its arrow to see its recordings. In Select mode, the boxes by
the day and by each drive select the whole day or drive.
