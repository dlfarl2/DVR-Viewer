package main

// Reading the SD card on Linux without running the whole app as root: when the card is
// needed, the app runs a copy of itself through pkexec, which shows the desktop's
// password prompt (polkit; the installed policy explains what it is for). That copy
// opens the card read-only and passes the open disk back over its standard output, a
// Unix socket (SCM_RIGHTS), then exits.

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/dlfarl2/dvr-viewer/dvr"
)

const isMac = false

const helperFlag = "--open-card"

var errCancelled = errors.New("the card wasn't opened because no password was entered. Press Search to try again")

// wholeDisks lists the disks a card could be: /dev/sdX and /dev/mmcblkN.
func wholeDisks() []string {
	var out []string
	for _, pat := range []string{"/dev/sd[a-z]", "/dev/mmcblk[0-9]", "/dev/mmcblk[0-9][0-9]"} {
		m, _ := filepath.Glob(pat)
		out = append(out, m...)
	}
	sort.Strings(out)
	return out
}

func isBlockDevice(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode()&os.ModeDevice != 0 && st.Mode()&os.ModeCharDevice == 0
}

// runHelper handles "--open-card [disk]" in the copy started by pkexec.
func runHelper() bool {
	if len(os.Args) < 2 || os.Args[1] != helperFlag {
		return false
	}
	var paths []string
	if len(os.Args) > 2 {
		if !isBlockDevice(os.Args[2]) {
			fmt.Fprintln(os.Stderr, "not a disk:", os.Args[2])
			os.Exit(2)
		}
		paths = []string{os.Args[2]}
	} else {
		paths = wholeDisks()
	}
	for _, p := range paths {
		f, err := os.Open(p) // read-only
		if err != nil {
			continue
		}
		// Only a disk that holds a DVR card is handed back, even when one is named: the
		// password was asked for to read the card, not any disk.
		if ok, _ := dvr.IsTeswell(f); !ok {
			f.Close()
			continue
		}
		if err := sendFD(os.Stdout, f, p); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(3)
		}
		os.Exit(0)
	}
	fmt.Fprintln(os.Stderr, "no DVR card found")
	os.Exit(1)
	return true
}

// sendFD passes f (and its name as the message) over the socket conn.
func sendFD(conn *os.File, f *os.File, name string) error {
	c, err := net.FileConn(conn)
	if err != nil {
		return err
	}
	defer c.Close()
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return errors.New("standard output is not a socket")
	}
	_, _, err = uc.WriteMsgUnix([]byte(name), syscall.UnixRights(int(f.Fd())), nil)
	return err
}

// elevatedOpen runs the helper through pkexec; path "" searches the disks for the card.
func elevatedOpen(path string) (*os.File, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return nil, errors.New("reading the SD card needs pkexec (polkit), which isn't installed; or start DVR Viewer with sudo")
	}
	args := []string{exe, helperFlag}
	if path != "" {
		args = append(args, path)
	}
	f, stderr, err := receiveFD(exec.Command(pkexec, args...), path)
	if err == nil {
		return f, nil
	}
	log.Printf("pkexec helper: %v %s", err, stderr)
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		switch ee.ExitCode() {
		case 126:
			return nil, errCancelled
		case 127:
			return nil, errors.New("couldn't ask for the password (no polkit authentication agent is running); start DVR Viewer with sudo instead")
		case 1:
			return nil, errors.New("no DVR SD card found. Insert the card and press Search again")
		}
	}
	if stderr != "" {
		return nil, fmt.Errorf("couldn't open the card: %s", stderr)
	}
	return nil, fmt.Errorf("couldn't open the card: %v", err)
}

// detectCard reads the disks directly when allowed (root, or the "disk" group),
// otherwise asks for the password once and lets the helper search.
func detectCard() (dvr.DiskReader, string, error) {
	if d := dvr.DetectCards(); len(d.Found) > 0 {
		if f, err := os.Open(d.Found[0]); err == nil {
			return f, d.Found[0], nil
		}
	}
	f, err := elevatedOpen("")
	if err != nil {
		return nil, "", err
	}
	return f, f.Name(), nil
}

func openDevice(path string) (dvr.DiskReader, error) {
	if !strings.HasPrefix(path, "/dev/") {
		return nil, fmt.Errorf("permission denied opening %s", path)
	}
	f, err := elevatedOpen(path)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func reveal(path string) error {
	// Select the file where the file manager supports it, else open its folder.
	uri := "file://" + path
	if err := exec.Command("dbus-send", "--session", "--dest=org.freedesktop.FileManager1", "--type=method_call",
		"/org/freedesktop/FileManager1", "org.freedesktop.FileManager1.ShowItems",
		"array:string:"+uri, "string:").Run(); err == nil {
		return nil
	}
	return exec.Command("xdg-open", filepath.Dir(path)).Start()
}

func init() {
	// WebKitGTK's DMA-BUF renderer shows a blank window on some graphics drivers and in
	// virtual machines; the fallback works everywhere.
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
}
