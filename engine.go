package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The playback engine is the same everywhere: Google's Chrome for Testing,
// which carries Google's Widevine CDM inside it, downloaded from Google into
// amtui's own folder. It may not be bundled into amtui, but it needs no
// installer and no sudo.

type enginePlatform struct {
	cft string // Chrome for Testing platform name
	exe string // browser executable inside the unpacked zip
}

func currentEnginePlatform() (enginePlatform, error) {
	if runtime.GOOS == "linux" {
		if m, _ := filepath.Glob("/lib/ld-musl-*"); len(m) > 0 {
			return enginePlatform{}, errors.New("Chrome needs glibc; musl systems such as Alpine cannot run the playback engine")
		}
	}
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		return enginePlatform{"linux64", "chrome-linux64/chrome"}, nil
	case "linux/arm64":
		return enginePlatform{"linux-arm64", "chrome-linux-arm64/chrome"}, nil
	case "darwin/arm64":
		return enginePlatform{"mac-arm64", "chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"}, nil
	case "darwin/amd64":
		return enginePlatform{"mac-x64", "chrome-mac-x64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"}, nil
	}
	return enginePlatform{}, fmt.Errorf("no playback engine for %s/%s", runtime.GOOS, runtime.GOARCH)
}

var dlClient = &http.Client{Timeout: 15 * time.Minute}

func httpGet(url string) ([]byte, error) {
	resp, err := dlClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// ---------- Chrome for Testing ----------

// latestChrome returns the stable Chrome for Testing version and zip URL.
func latestChrome(p enginePlatform) (version, url string, err error) {
	data, err := httpGet("https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json")
	if err != nil {
		return "", "", err
	}
	var doc struct {
		Channels map[string]struct {
			Version   string `json:"version"`
			Downloads struct {
				Chrome []struct{ Platform, URL string } `json:"chrome"`
			} `json:"downloads"`
		} `json:"channels"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", "", err
	}
	st := doc.Channels["Stable"]
	for _, d := range st.Downloads.Chrome {
		if d.Platform == p.cft {
			return st.Version, d.URL, nil
		}
	}
	return "", "", fmt.Errorf("Chrome for Testing %s has no %s build", st.Version, p.cft)
}

// installChrome unpacks Chrome for Testing into dir/chrome-<version> and
// returns the browser executable.
func installChrome(dir string, p enginePlatform, progress func(string)) (string, string, error) {
	version, url, err := latestChrome(p)
	if err != nil {
		return "", "", err
	}
	dest := filepath.Join(dir, "chrome-"+version)
	exe := filepath.Join(dest, p.exe)
	if _, err := os.Stat(exe); err == nil {
		return exe, version, nil
	}
	progress("downloading Chrome for Testing " + version)
	data, err := httpGet(url)
	if err != nil {
		return "", "", err
	}
	tmp := dest + ".partial"
	os.RemoveAll(tmp)
	if err := unzip(data, tmp); err != nil {
		return "", "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", "", err
	}
	return exe, version, nil
}

// unzip keeps file modes and symlinks (the macOS app bundle needs both).
func unzip(data []byte, dest string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		path := filepath.Join(dest, f.Name)
		if !strings.HasPrefix(path, filepath.Clean(dest)+string(os.PathSeparator)) {
			return fmt.Errorf("bad path in archive: %s", f.Name)
		}
		mode := f.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		if mode&os.ModeSymlink != 0 {
			if err := os.Symlink(string(body), path); err != nil {
				return err
			}
			continue
		}
		if err := os.WriteFile(path, body, mode.Perm()|0o200); err != nil {
			return err
		}
	}
	return nil
}

// ---------- Widevine ----------

// Chrome for Testing ships Widevine inside it (WidevineCdm next to the
// binary on Linux, in the framework on macOS); bundledWidevine reads its
// version for display.
func bundledWidevine(exe string) string {
	root := filepath.Dir(exe)
	if runtime.GOOS == "darwin" {
		// .../Google Chrome for Testing.app/Contents/MacOS/<exe>
		root = filepath.Join(filepath.Dir(root), "Frameworks")
	}
	var found string
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && found == "" && d.Name() == "manifest.json" && filepath.Base(filepath.Dir(path)) == "WidevineCdm" {
			var m struct {
				Version string `json:"version"`
			}
			if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &m) == nil {
				found = m.Version
			}
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// ---------- setup ----------

// engineState records what setup installed, so a normal start needs no
// network at all.
type engineState struct {
	Chrome        string `json:"chrome"`
	ChromeVersion string `json:"chrome_version"`
	Widevine      string `json:"widevine"`
}

func engineDir() string { return filepath.Join(dataDir(), "engine") }

func engineStateFile() string { return filepath.Join(engineDir(), "engine.json") }

func loadEngineState() (engineState, bool) {
	var st engineState
	data, err := os.ReadFile(engineStateFile())
	if err != nil || json.Unmarshal(data, &st) != nil {
		return st, false
	}
	if _, err := os.Stat(st.Chrome); err != nil {
		return st, false
	}
	return st, true
}

func printProgress(s string) { fmt.Println("amtui: " + s) }

// setupEngine makes sure Chrome for Testing and Widevine are in place. With
// update it also fetches newer versions and removes the old ones.
func setupEngine(update bool, progress func(string)) (engineState, error) {
	if st, ok := loadEngineState(); ok && !update {
		return st, nil
	}
	p, err := currentEnginePlatform()
	if err != nil {
		return engineState{}, err
	}
	if _, ok := loadEngineState(); !ok {
		progress("first run: getting the playback engine from Google (Chrome for Testing with Widevine, about 170 MB, once)")
	}
	if err := os.MkdirAll(profileDir(), 0o755); err != nil {
		return engineState{}, err
	}
	exe, version, err := installChrome(engineDir(), p, progress)
	if err != nil {
		return engineState{}, fmt.Errorf("could not get Chrome for Testing: %w", err)
	}
	if err := ensureLibs(exe, progress); err != nil {
		return engineState{}, err
	}
	// Earlier versions put a separate Widevine into the profile; the one
	// inside Chrome for Testing is the one to use now.
	os.RemoveAll(filepath.Join(profileDir(), "WidevineCdm"))
	st := engineState{Chrome: exe, ChromeVersion: version, Widevine: bundledWidevine(exe)}
	data, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(engineStateFile(), data, 0o644); err != nil {
		return st, err
	}
	pruneOld(engineDir(), "chrome-", "chrome-"+version)
	return st, nil
}

// pruneOld removes the directories in dir that start with prefix, except keep.
func pruneOld(dir, prefix, keep string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), prefix) && e.Name() != keep {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// platformFlags are the Chrome switches every launch needs here.
func platformFlags() []string {
	var f []string
	// Chrome refuses to start as root unless its sandbox is off (containers,
	// CI). A normal user keeps the sandbox.
	if os.Geteuid() == 0 {
		f = append(f, "--no-sandbox")
	}
	// On macOS Chrome asks for the login Keychain on its first start; a hidden
	// browser cannot show that prompt. The mock keychain keeps the profile's
	// own key instead.
	if runtime.GOOS == "darwin" {
		f = append(f, "--use-mock-keychain")
	}
	return f
}

// componentUpdateFlags returns the switches that decide whether Chrome may
// keep its components (above all Widevine) up to date. On Linux the Widevine
// copy inside Chrome for Testing registers as it is, so updates are off: they
// would only download another one into the profile. On macOS that copy stays
// unregistered unless the component updater runs — without it every song
// plays as a 90-second preview instead of full DRM playback.
func componentUpdateFlags() []string {
	if runtime.GOOS == "linux" {
		return []string{"--disable-component-update"}
	}
	return nil
}
