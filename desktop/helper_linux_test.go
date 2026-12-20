package main

import (
	"github.com/dlfarl2/dvr-viewer/dvr"
	"io"
	"os"
	"os/exec"
	"testing"
)

// sendFD (the pkexec helper's side) and receiveFD (the app's side) pass an open file.
func TestHelperSendFD(t *testing.T) {
	if os.Getenv("SEND_FD_FILE") != "" {
		return // handled in TestMain's helper mode below
	}
	p := t.TempDir() + "/disk.img"
	os.WriteFile(p, []byte("Teswell"), 0o644)
	cmd := exec.Command(os.Args[0], "-test.run=none")
	cmd.Env = append(os.Environ(), "FAKE_AUTHOPEN=sendfd", "SEND_FD_FILE="+p)
	f, _, err := receiveFD(cmd, "")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Name() != p {
		t.Errorf("name %q", f.Name())
	}
	b, _ := io.ReadAll(f)
	if string(b) != "Teswell" {
		t.Errorf("read %q", b)
	}
}

// With DVR_TEST_DISK set to a block device holding a card image (e.g. a read-only loop
// device) and a pkexec on PATH, the whole helper round trip is exercised.
func TestElevatedOpen(t *testing.T) {
	disk := os.Getenv("DVR_TEST_DISK")
	if disk == "" {
		t.Skip("DVR_TEST_DISK not set")
	}
	f, err := elevatedOpen(disk)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if ok, err := dvr.IsTeswell(f); !ok {
		t.Fatalf("not a card: %v", err)
	}
}
