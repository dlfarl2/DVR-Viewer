//go:build darwin || linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// receiveFD runs cmd with its standard output connected to a socket and returns the
// file descriptor the command sends over it (as macOS's authopen -stdoutpipe does).
// The command's error output is returned for messages.
func receiveFD(cmd *exec.Cmd, name string) (*os.File, string, error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, "", err
	}
	ours := os.NewFile(uintptr(fds[0]), "fdpass")
	theirs := os.NewFile(uintptr(fds[1]), "fdpass-child")
	defer ours.Close()
	cmd.Stdout = theirs
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		theirs.Close()
		return nil, "", err
	}
	theirs.Close()

	conn, err := net.FileConn(ours)
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, "", err
	}
	defer conn.Close()
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, "", errors.New("unexpected socket type")
	}
	buf := make([]byte, 256)
	oob := make([]byte, syscall.CmsgSpace(4*4))
	n, oobn, _, _, rerr := uc.ReadMsgUnix(buf, oob)
	if name == "" && n > 0 && buf[0] == '/' {
		name = string(buf[:n])
	}
	werr := cmd.Wait()
	msg := strings.TrimSpace(stderr.String())

	if rerr == nil && oobn > 0 {
		if msgs, err := syscall.ParseSocketControlMessage(oob[:oobn]); err == nil {
			for i := range msgs {
				got, err := syscall.ParseUnixRights(&msgs[i])
				if err != nil || len(got) == 0 {
					continue
				}
				for _, extra := range got[1:] {
					syscall.Close(extra)
				}
				return os.NewFile(uintptr(got[0]), name), msg, nil
			}
		}
	}
	if werr != nil {
		return nil, msg, werr
	}
	if rerr != nil {
		return nil, msg, rerr
	}
	return nil, msg, fmt.Errorf("no file was received")
}
