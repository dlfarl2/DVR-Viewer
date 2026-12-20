DVR Viewer for Linux
====================

Plays the recordings on a Teswell vehicle DVR's SD card. It only reads the card - nothing
on the card is ever changed.

Start: from the applications menu (DVR Viewer), or run "dvr-viewer".

Reading the SD card: insert the card (in the computer's slot or a USB card reader) and
press "Search for SD card". Your desktop asks for your password so DVR Viewer can read
the card. If your file manager offers to format the card: don't - the video is in an area
it doesn't understand.

Card images: "Open card image file..." or "Open card image folder..." in the same dialog.

Exports: a Save dialog asks where to put each export (a folder picker when there are
several files). MP4 export, one video with all cameras and chapter markers need ffmpeg:
    sudo apt install ffmpeg        (Ubuntu, Debian, Mint)
    sudo dnf install ffmpeg        (Fedora, with RPM Fusion enabled)
then restart DVR Viewer. Without ffmpeg, exports are .mov files.

If the window stays blank: start it from a terminal with
    WEBKIT_DISABLE_COMPOSITING_MODE=1 dvr-viewer
Problems: the log is in ~/.cache/DVR Viewer/dvrviewer.log
Full guide, updates and problem reports: https://github.com/dlfarl2/DVR-Viewer
