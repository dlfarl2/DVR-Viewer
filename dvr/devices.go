package dvr

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
)

// candidateDevices lists raw disk paths worth checking for a Teswell card.
func candidateDevices() []string {
	var out []string
	switch runtime.GOOS {
	case "darwin":
		for i := 1; i < 32; i++ {
			out = append(out, fmt.Sprintf("/dev/rdisk%d", i))
		}
	case "windows":
		for i := 0; i < 32; i++ {
			out = append(out, fmt.Sprintf(`\\.\PhysicalDrive%d`, i))
		}
	default:
		for c := 'a'; c <= 'z'; c++ {
			out = append(out, fmt.Sprintf("/dev/sd%c", c))
		}
		for i := 0; i < 10; i++ {
			out = append(out, fmt.Sprintf("/dev/mmcblk%d", i))
		}
		for i := 0; i < 16; i++ {
			out = append(out, fmt.Sprintf("/dev/loop%d", i))
		}
	}
	return out
}

type DetectResult struct {
	Found          []string `json:"found"`
	PermissionHint bool     `json:"permissionHint"` // some disks could not be opened for lack of rights
}

// DetectCards looks for a Teswell card among the computer's disks.
func DetectCards() DetectResult {
	var r DetectResult
	for _, p := range candidateDevices() {
		ok, err := HasTeswellHeader(p)
		if ok {
			r.Found = append(r.Found, p)
			continue
		}
		if err != nil && (errors.Is(err, fs.ErrPermission) || os.IsPermission(err)) {
			r.PermissionHint = true
		}
	}
	return r
}

// AdminHint explains how to start DVR Viewer with the rights needed to read a card.
func AdminHint() string {
	switch runtime.GOOS {
	case "darwin":
		return "Reading the SD card needs your Mac password: start DVR Viewer with the 'Start DVR Viewer.command' file (or 'sudo ./dvrviewer-mac')."
	case "windows":
		return "Reading the SD card needs administrator rights: right-click dvrviewer.exe and choose 'Run as administrator'."
	default:
		return "Reading the SD card needs root: start it with 'sudo ./dvrviewer-linux'."
	}
}
