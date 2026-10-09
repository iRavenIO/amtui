package main

import (
	"os"
	"path/filepath"
)

// macOS cannot capture what the speakers play (or loop the mic into them)
// without a virtual audio device, so the visualizer and karaoke are off.
var audioUnavailable = "not available on macOS (it needs a virtual audio device to capture the sound)"

const notSignedIn = "Not signed in to Apple Music. Run:  amtui login"

// dataDir holds the browser profile, the engine and amtui's settings
// (~/Library/Application Support/amtui).
func dataDir() string {
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "amtui")
	}
	return filepath.Join(os.Getenv("HOME"), ".local/share/applemusic-tui")
}
