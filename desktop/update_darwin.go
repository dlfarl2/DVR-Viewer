package main

// Mac: the update is the release's .dmg. Its "DVR Viewer.app" is copied next to the running
// app, then a small script waits for the app to quit, swaps the two and opens the new one.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const updateFileKind = "mac"

// appBundle is the running "DVR Viewer.app", or "" when not run from an app bundle.
func appBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exe, _ = filepath.EvalSymlinks(exe)
	b := filepath.Dir(filepath.Dir(filepath.Dir(exe))) // …/X.app/Contents/MacOS/exe
	if !strings.HasSuffix(b, ".app") {
		return ""
	}
	return b
}

func canInstallUpdates() bool { return appBundle() != "" }

func installUpdate(dmg string, quit func()) error {
	app := appBundle()
	if app == "" {
		return errors.New("this copy isn't an installed app")
	}
	if strings.Contains(app, "/AppTranslocation/") {
		return errors.New("move DVR Viewer to the Applications folder first (macOS runs it from a temporary place until then)")
	}
	parent := filepath.Dir(app)
	probe, err := os.CreateTemp(parent, ".dvrviewer-update-")
	if err != nil {
		return fmt.Errorf("can't write to %s; download the update from the releases page instead", parent)
	}
	probe.Close()
	os.Remove(probe.Name())

	mnt, err := os.MkdirTemp("", "dvrviewer-dmg-")
	if err != nil {
		return err
	}
	if out, err := exec.Command("/usr/bin/hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen",
		"-mountpoint", mnt, dmg).CombinedOutput(); err != nil {
		return fmt.Errorf("couldn't open the update: %s", strings.TrimSpace(string(out)))
	}
	defer exec.Command("/usr/bin/hdiutil", "detach", "-force", mnt).Run()
	src := filepath.Join(mnt, "DVR Viewer.app")
	if _, err := os.Stat(filepath.Join(src, "Contents", "Info.plist")); err != nil {
		return errors.New("the update doesn't contain DVR Viewer.app")
	}
	staged := app + ".update"
	os.RemoveAll(staged)
	if out, err := exec.Command("/usr/bin/ditto", src, staged).CombinedOutput(); err != nil {
		os.RemoveAll(staged)
		return fmt.Errorf("couldn't copy the update: %s", strings.TrimSpace(string(out)))
	}
	exec.Command("/usr/bin/xattr", "-dr", "com.apple.quarantine", staged).Run()

	// Swap after this process has exited; keep the old app if anything fails.
	script := `pid=$1; app=$2; new=$3
while kill -0 "$pid" 2>/dev/null; do sleep 0.2; done
rm -rf "$app.old"
if mv "$app" "$app.old" && mv "$new" "$app"; then rm -rf "$app.old"; else mv "$app.old" "$app" 2>/dev/null; fi
open "$app"
rm -rf "$(dirname "$4")"`
	cmd := exec.Command("/bin/sh", "-c", script, "dvrviewer-update", fmt.Sprint(os.Getpid()), app, staged, dmg)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		os.RemoveAll(staged)
		return err
	}
	go quit()
	return nil
}

func runUpdater() bool { return false }
