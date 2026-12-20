//go:build linux

package main

import "os"

var sendFDForTest = func(c, f *os.File, name string) error { return sendFD(c, f, name) }
