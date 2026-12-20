package main

// Reading the SD card on a Mac without running the whole app as root: macOS's own
// helper /usr/libexec/authopen shows the standard password dialog, opens the disk
// (read-only) and passes the open file back over a socket.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/dlfarl2/dvr-viewer/dvr"
)

const isMac = true

var errCancelled = errors.New("the card wasn't opened because no password was entered. Press Search to try again")

func openDevice(path string) (dvr.DiskReader, error) {
	if !strings.HasPrefix(path, "/dev/") {
		return nil, fmt.Errorf("permission denied opening %s", path)
	}
	f, err := authOpen(path)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// authOpen opens path read-only through authopen, which asks for an administrator
// password (the request is for reading this one disk only).
func authOpen(path string) (*os.File, error) {
	cmd := exec.Command("/usr/libexec/authopen", "-stdoutpipe", "-o", fmt.Sprint(os.O_RDONLY), path)
	f, stderr, err := receiveFD(cmd, path)
	if err == nil {
		return f, nil
	}
	log.Printf("authopen %s failed: %v %s", path, err, stderr)
	if stderr == "" || strings.Contains(stderr, "not permitted") || strings.Contains(strings.ToLower(stderr), "cancel") {
		return nil, errCancelled
	}
	return nil, fmt.Errorf("couldn't open the card: %s", stderr)
}

// externalDisk is an external physical disk as listed by diskutil.
type externalDisk struct {
	ID         string // disk4
	Size       int64
	Partitions []struct {
		Content    string
		Size       int64
		VolumeName string
	}
}

// looksLikeDVR: a Teswell card has one small FAT32 partition and keeps its recordings
// in the unpartitioned space after it.
func (d externalDisk) looksLikeDVR() bool {
	var used int64
	fat := false
	for _, p := range d.Partitions {
		used += p.Size
		if strings.Contains(p.Content, "FAT_32") {
			fat = true
		}
	}
	return fat && used < d.Size/2
}

func listExternalDisks() ([]externalDisk, error) {
	out, err := exec.Command("/bin/sh", "-c",
		"/usr/sbin/diskutil list -plist external physical | /usr/bin/plutil -convert json -o - -").Output()
	if err != nil {
		return nil, fmt.Errorf("couldn't list disks: %w", err)
	}
	var l struct {
		AllDisksAndPartitions []struct {
			DeviceIdentifier string
			Size             int64
			Partitions       []struct {
				Content    string
				Size       int64
				VolumeName string
			}
		}
	}
	if err := json.Unmarshal(out, &l); err != nil {
		return nil, err
	}
	var disks []externalDisk
	for _, d := range l.AllDisksAndPartitions {
		disks = append(disks, externalDisk{ID: d.DeviceIdentifier, Size: d.Size, Partitions: d.Partitions})
	}
	return disks, nil
}

// detectCard finds the SD card among the external disks. Disks laid out like a DVR card
// are tried first; the password is asked for each disk that has to be opened.
func detectCard() (dvr.DiskReader, string, error) {
	disks, err := listExternalDisks()
	if err != nil {
		return nil, "", err
	}
	if len(disks) == 0 {
		return nil, "", errors.New("no SD card found. Insert the card (in the Mac's slot or a USB card reader) and press Search again")
	}
	sort.SliceStable(disks, func(i, j int) bool { return disks[i].looksLikeDVR() && !disks[j].looksLikeDVR() })
	for _, d := range disks {
		path := "/dev/r" + d.ID
		var f *os.File
		f, err = os.Open(path) // works if the app was started as root
		if err != nil {
			f, err = authOpen(path)
		}
		if errors.Is(err, errCancelled) {
			return nil, "", err
		}
		if err != nil {
			log.Printf("%s: %v", path, err)
			continue
		}
		if ok, _ := dvr.IsTeswell(f); ok {
			return f, path, nil
		}
		f.Close()
	}
	return nil, "", errors.New("none of the attached disks is a DVR SD card")
}

func runHelper() bool { return false }

func reveal(path string) error { return exec.Command("/usr/bin/open", "-R", path).Start() }
