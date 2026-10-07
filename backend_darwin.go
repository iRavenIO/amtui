package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// On macOS the Music app plays the music and amtui controls it with
// osascript (see musicapp.go). There is no helper process to start or stop.

// dataDir holds amtui's small settings files.
func dataDir() string {
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "amtui")
	}
	return filepath.Join(os.Getenv("HOME"), ".local/share/applemusic-tui")
}

func artCacheDir() string {
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "amtui")
	}
	return filepath.Join(os.TempDir(), "amtui")
}

// osascript runs a script and returns its output. An empty lang means
// AppleScript. Calls that fail are mapped to errors the UI can show.
func osascript(timeout time.Duration) func(lang, script string, argv ...string) (string, error) {
	return func(lang, script string, argv ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		args := []string{}
		if lang != "" {
			args = append(args, "-l", lang)
		}
		args = append(args, "-e", script)
		args = append(args, argv...)
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, "osascript", args...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return "", errors.New("Music did not answer in time")
			}
			if stderr.Len() == 0 {
				return "", err
			}
			return "", osaError(stderr.String())
		}
		return stdout.String(), nil
	}
}

func launchMusic() error {
	// -g: do not steal focus, -j: launch hidden.
	if out, err := exec.Command("open", "-g", "-j", "-a", "Music").CombinedOutput(); err != nil {
		return fmt.Errorf("could not start the Music app: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func openURL(u string) error {
	if out, err := exec.Command("open", u).CombinedOutput(); err != nil {
		return fmt.Errorf("could not open %s: %s", u, strings.TrimSpace(string(out)))
	}
	return nil
}

func newDarwinPlayer(timeout time.Duration) *musicApp {
	m := newMusicApp()
	m.run = osascript(timeout)
	m.launch = launchMusic
	m.open = openURL
	m.artDir = artCacheDir()
	return m
}

// ensureEngine makes sure the Music app is running and that macOS lets amtui
// control it. The first call may wait on the Automation permission prompt.
func ensureEngine() (Player, bool, error) {
	os.MkdirAll(dataDir(), 0o755)
	m := newDarwinPlayer(30 * time.Second)
	probe := newDarwinPlayer(120 * time.Second) // waits for the permission prompt
	if err := launchMusic(); err != nil {
		return nil, false, err
	}
	deadline := time.Now().Add(60 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		var v string
		lastErr = probe.jxa(jsProbe, nil, &v)
		if lastErr == nil {
			return m, true, nil
		}
		if errors.Is(lastErr, errAutomation) {
			break
		}
		time.Sleep(time.Second)
	}
	return nil, false, fmt.Errorf("Music is not ready: %w", lastErr)
}

// statusPlayer is used by `amtui status`; asking for the state never starts Music.
func statusPlayer() Player {
	m := newDarwinPlayer(5 * time.Second)
	m.lite = true
	return m
}

// stopEngine stops playback; Music itself stays open.
func stopEngine() {
	newDarwinPlayer(5*time.Second).Call(nil, "stop")
}

func login() {
	fmt.Println("amtui uses the Music app on macOS. Open Music, sign in to Apple Music there, then run: amtui")
}
