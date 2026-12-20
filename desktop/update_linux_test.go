package main

import "testing"

func TestPackageError(t *testing.T) {
	for out, want := range map[string]string{
		"Reading package lists...\nE: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 812 (unattended-upgr)\nE: Unable to acquire the dpkg frontend lock\nexit status 100": "E: Unable to acquire the dpkg frontend lock",
		"Error: Failed to download metadata for repo 'dvr-viewer'\nexit status 1": "Error: Failed to download metadata for repo 'dvr-viewer'",
		"something odd\nexit status 2\n":                                          "exit status 2",
	} {
		if got := packageError(out); got != want {
			t.Errorf("packageError(%q) = %q, want %q", out, got, want)
		}
	}
}
