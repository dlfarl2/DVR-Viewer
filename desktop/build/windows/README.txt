DVR Viewer for Windows
======================

Plays the recordings on a Teswell vehicle DVR's SD card. It only reads the card - nothing
on the card is ever changed.

Start: Start menu > DVR Viewer (or the desktop shortcut).

Reading the SD card: insert the card and press "Search for SD card". Windows asks "Do you
want to allow this app to make changes to your device?" - choose Yes. (Reading a card's
raw data needs administrator permission; DVR Viewer only uses it to open the card for
reading.) Because DVR Viewer isn't signed, the prompt shows "Unknown publisher".
If Windows offers to format or scan/fix the card: always choose Cancel - the DVR's video
is in an area Windows doesn't understand, and formatting would erase it.

Card images: "Open card image file..." or "Open card image folder..." in the same dialog.

Exports: when an export finishes, a Save dialog asks where to put the video (a folder
picker when there are several files). MP4 export, one video with all cameras and chapter
markers need ffmpeg:
    winget install Gyan.FFmpeg        (in a Command Prompt or PowerShell window)
then restart DVR Viewer. Without ffmpeg, exports are .mov files (they play in VLC and in
the Windows Media Player / Films & TV apps).

Installing: if Windows SmartScreen says "Windows protected your PC" when running the
installer, click "More info" > "Run anyway" (DVR Viewer isn't signed).
The app uses Microsoft Edge WebView2, which comes with Windows 11 and up-to-date Windows 10.

Uninstall: Settings > Apps > Installed apps > DVR Viewer > Uninstall.

Problems: the log is in %LOCALAPPDATA%\DVR Viewer\dvrviewer.log
Full guide, updates and problem reports: https://github.com/dlfarl2/DVR-Viewer
