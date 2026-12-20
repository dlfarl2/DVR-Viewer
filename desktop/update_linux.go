package main

// Linux: updates come from the DVR Viewer package repository that the .deb/.rpm installs.
// "Install" upgrades just the dvr-viewer package through pkexec (the polkit policy allows
// only "dvr-viewer --update-package"), then starts the new version.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
)

const updateFileKind = "" // no download: the package manager fetches it

const updateFlag = "--update-package"

const installedPath = "/usr/bin/dvr-viewer"

// The package's own apt source (see build/build-linux.sh).
const aptSource = "/etc/apt/sources.list.d/dvr-viewer.sources"

func canInstallUpdates() bool {
	exe, err := os.Executable()
	return err == nil && exe == installedPath
}

func installUpdate(_ string, quit func()) error {
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return errors.New("install it with your system's software updater")
	}
	out, err := exec.Command(pkexec, installedPath, updateFlag).CombinedOutput()
	log.Printf("package update: %v\n%s", err, out)
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && (ee.ExitCode() == 126 || ee.ExitCode() == 127) {
			return errors.New("no password was entered")
		}
		return fmt.Errorf("the package manager reported: %s", packageError(string(out)))
	}
	if err := exec.Command(installedPath).Start(); err != nil {
		return err
	}
	go quit()
	return nil
}

// runUpdater handles "--update-package" in the copy started by pkexec (as root).
func runUpdater() bool {
	if len(os.Args) != 2 || os.Args[1] != updateFlag {
		return false
	}
	run := func(name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		return cmd.Run()
	}
	var err error
	switch {
	case lookPath("apt-get"):
		// Wait (up to 5 minutes) instead of failing if the system's own automatic updates
		// are using apt, which is common just after a computer starts.
		wait := "-o=DPkg::Lock::Timeout=300"
		// Refresh only DVR Viewer's repository, so a broken or unreachable source elsewhere
		// on the system (an install disc, a third-party repository) can't stop the update.
		if _, e := os.Stat(aptSource); e == nil {
			err = run("apt-get", "update", "-q", wait, "-o=Dir::Etc::SourceList="+aptSource,
				"-o=Dir::Etc::SourceParts=-", "-o=APT::Get::List-Cleanup=0")
		} else {
			err = run("apt-get", "update", "-q", wait)
		}
		if err == nil {
			err = run("apt-get", "install", "-y", "-q", wait, "--only-upgrade", "dvr-viewer")
		}
	case lookPath("dnf"):
		err = run("dnf", "-y", "--refresh", "upgrade", "dvr-viewer")
	default:
		err = errors.New("no apt-get or dnf found")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
	return true
}

func lookPath(name string) bool { _, err := exec.LookPath(name); return err == nil }

// packageError picks the package manager's own explanation out of its output: apt's last
// "E:" line or dnf's last "Error:" line, else the last line.
func packageError(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "E: ") || strings.HasPrefix(l, "Error: ") {
			return l
		}
	}
	return strings.TrimSpace(lines[len(lines)-1])
}
