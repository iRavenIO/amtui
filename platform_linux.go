package main

import (
	"os"
	"path/filepath"
)

// Linux can capture the speakers and the mic with PipeWire, so nothing is
// switched off.
var audioUnavailable = ""

const notSignedIn = "Not signed in to Apple Music. Run:  amtui login"

// dataDir holds the browser profile, the engine and amtui's settings.
func dataDir() string {
	return filepath.Join(os.Getenv("HOME"), ".local/share/applemusic-tui")
}
