//go:build darwin || linux

package main

import (
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// The test binary doubles as a fake authopen: it opens a file and sends it over stdout.
func TestMain(m *testing.M) {
	runHelper() // exits if started as the card helper (Linux pkexec round trip test)
	switch os.Getenv("FAKE_AUTHOPEN") {
	case "send":
		f, err := os.Open(os.Args[len(os.Args)-1])
		if err != nil {
			os.Exit(2)
		}
		c, err := net.FileConn(os.Stdout)
		if err != nil {
			os.Exit(3)
		}
		rights := syscall.UnixRights(int(f.Fd()))
		if _, _, err := c.(*net.UnixConn).WriteMsgUnix([]byte{0}, rights, nil); err != nil {
			os.Exit(4)
		}
		os.Exit(0)
	case "sendfd": // the Linux helper's sending side
		f, err := os.Open(os.Getenv("SEND_FD_FILE"))
		if err != nil {
			os.Exit(2)
		}
		if err := sendFDForTest(os.Stdout, f, f.Name()); err != nil {
			os.Exit(3)
		}
		os.Exit(0)
	case "cancel":
		os.Stderr.WriteString("authopen: user cancelled\n")
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func fake(mode, path string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=none", path)
	cmd.Env = append(os.Environ(), "FAKE_AUTHOPEN="+mode)
	return cmd
}

func TestReceiveFD(t *testing.T) {
	p := t.TempDir() + "/disk.img"
	os.WriteFile(p, []byte("Teswell card"), 0o644)
	f, _, err := receiveFD(fake("send", p), p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	if string(b) != "Teswell card" {
		t.Fatalf("read %q", b)
	}

	_, msg, err := receiveFD(fake("cancel", p), p)
	if err == nil || !strings.Contains(msg, "cancelled") {
		t.Fatalf("cancel: err=%v msg=%q", err, msg)
	}
}
