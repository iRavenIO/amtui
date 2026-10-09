//go:build !linux

package main

// Chrome for Testing on macOS needs nothing from the system.
func ensureLibs(exe string, progress func(string)) error { return nil }
