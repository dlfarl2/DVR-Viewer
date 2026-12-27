# 0.4.0

- **H.265 recordings play and export.** If your DVR's **Code Fmt** is set to H.265, its
  recordings now work like H.264 ones, and a card can hold both. Playing them needs a device
  with an H.265 decoder: Macs have one, and so do most phones and many PCs. Where it's
  missing, DVR Viewer says so. On Windows, installing **HEVC Video Extensions** from the
  Microsoft Store may help.
- **Exporting H.265:** clips keep the DVR's original video. For someone whose device can't
  play it, check **Save space (re-encode)** to make an H.264 video instead (on a computer,
  with ffmpeg installed).
- **No more wrong place on the map without GPS.** With no GPS fix, some DVRs record a
  position in China. Recordings made without a fix no longer show it on the map, in place
  search or in exported videos. If a recording stays in one spot, its map now waits until
  the DVR's log has been read, which can take a few minutes the first time you open a card.
- **DVR health warns when the GPS antenna isn't connected.**
- **More alarm recordings are marked Alarm:** those set off by something wired to the DVR's
  alarm inputs, and those cut short because the power went off.
- **Video at 30 frames a second stays in step with the clock.** It used to run about 3
  seconds ahead over 5 minutes.
- **The export window** now says that cameras are re-encoded when **Save space** is checked,
  instead of "copied as recorded".
- **Windows:** clearing the saved data no longer fails if the app is saving at that moment.
