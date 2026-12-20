@echo off
rem Double-click to start DVR Viewer with the administrator rights needed to read the SD card.
powershell -NoProfile -Command "Start-Process -FilePath '%~dp0dvrviewer.exe' -Verb RunAs"
