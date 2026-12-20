//go:build darwin

package main

// The Mac's menu bar is part of the screen, not the window, and full screen hides it itself.
func showMenuBar(bool) {}
