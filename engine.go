package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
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

// The playback engine is the same everywhere: Google's Chrome for Testing
// with Google's Widevine CDM, both downloaded from Google into amtui's own
// folder. Neither may be bundled, but neither needs an installer or sudo.

type enginePlatform struct {
	cft      string // Chrome for Testing platform name
	exe      string // browser executable inside the unpacked zip
	os, arch string // Widevine update request
	platform string
}

func currentEnginePlatform() (enginePlatform, error) {
	if runtime.GOOS == "linux" {
		if m, _ := filepath.Glob("/lib/ld-musl-*"); len(m) > 0 {
			return enginePlatform{}, errors.New("Chrome needs glibc; musl systems such as Alpine cannot run the playback engine")
		}
	}
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		return enginePlatform{"linux64", "chrome-linux64/chrome", "linux", "x64", "Linux"}, nil
	case "linux/arm64":
		return enginePlatform{"linux-arm64", "chrome-linux-arm64/chrome", "linux", "arm64", "Linux"}, nil
	case "darwin/arm64":
		return enginePlatform{"mac-arm64", "chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing", "mac", "arm64", "Mac OS X"}, nil
	case "darwin/amd64":
		return enginePlatform{"mac-x64", "chrome-mac-x64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing", "mac", "x64", "Mac OS X"}, nil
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

const widevineAppID = "oimompecagnajdejgnnjijobebaeigek"

type widevineUpdate struct {
	Version, URL, SHA256 string
}

// latestWidevine asks Google's component updater, as Chrome itself does.
func latestWidevine(p enginePlatform, chromeVersion string) (widevineUpdate, error) {
	req := map[string]any{"request": map[string]any{
		"@os": p.os, "@updater": "chrome", "acceptformat": "crx3", "protocol": "3.1",
		"arch": p.arch, "nacl_arch": p.arch, "prodversion": chromeVersion, "updaterversion": chromeVersion,
		"os":  map[string]any{"arch": p.arch, "platform": p.platform, "version": "1"},
		"app": []any{map[string]any{"appid": widevineAppID, "version": "0.0.0.0", "updatecheck": map[string]any{}}},
	}}
	body, _ := json.Marshal(req)
	resp, err := dlClient.Post("https://update.googleapis.com/service/update2/json", "application/json", bytes.NewReader(body))
	if err != nil {
		return widevineUpdate{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return widevineUpdate{}, err
	}
	data = bytes.TrimPrefix(data, []byte(")]}'"))
	var doc struct {
		Response struct {
			App []struct {
				UpdateCheck struct {
					Status string `json:"status"`
					URLs   struct {
						URL []struct {
							Codebase string `json:"codebase"`
						} `json:"url"`
					} `json:"urls"`
					Manifest struct {
						Version  string `json:"version"`
						Packages struct {
							Package []struct {
								Name   string `json:"name"`
								SHA256 string `json:"hash_sha256"`
							} `json:"package"`
						} `json:"packages"`
					} `json:"manifest"`
				} `json:"updatecheck"`
			} `json:"app"`
		} `json:"response"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return widevineUpdate{}, fmt.Errorf("widevine update answer: %w", err)
	}
	if len(doc.Response.App) == 0 || doc.Response.App[0].UpdateCheck.Status != "ok" {
		return widevineUpdate{}, errors.New("Google offered no Widevine for this platform")
	}
	uc := doc.Response.App[0].UpdateCheck
	pkg := uc.Manifest.Packages.Package[0]
	base := ""
	for _, u := range uc.URLs.URL {
		if strings.HasPrefix(u.Codebase, "https://") {
			base = u.Codebase
			break
		}
	}
	if base == "" && len(uc.URLs.URL) > 0 {
		base = strings.Replace(uc.URLs.URL[0].Codebase, "http://", "https://", 1)
	}
	return widevineUpdate{uc.Manifest.Version, base + pkg.Name, pkg.SHA256}, nil
}

// installWidevine puts the CDM where Chrome's component updater keeps it,
// <profile>/WidevineCdm/<version>, and writes the hint Linux Chrome reads.
func installWidevine(profile string, p enginePlatform, chromeVersion string, progress func(string)) (string, error) {
	up, err := latestWidevine(p, chromeVersion)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(profile, "WidevineCdm", up.Version)
	if _, err := os.Stat(filepath.Join(dest, "manifest.json")); err != nil {
		progress("downloading Widevine " + up.Version)
		crx, err := httpGet(up.URL)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(crx)
		if hex.EncodeToString(sum[:]) != up.SHA256 {
			return "", errors.New("Widevine download does not match Google's checksum")
		}
		zipData, err := crx3Zip(crx)
		if err != nil {
			return "", err
		}
		tmp := dest + ".partial"
		os.RemoveAll(tmp)
		if err := unzip(zipData, tmp); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, dest); err != nil {
			return "", err
		}
	}
	hint, _ := json.Marshal(map[string]string{"Path": dest})
	if err := os.WriteFile(filepath.Join(profile, "WidevineCdm", "latest-component-updated-widevine-cdm"), hint, 0o644); err != nil {
		return "", err
	}
	return up.Version, nil
}

// crx3Zip strips the CRX3 header: "Cr24", version 3, header length, header.
func crx3Zip(crx []byte) ([]byte, error) {
	if len(crx) < 12 || string(crx[:4]) != "Cr24" || binary.LittleEndian.Uint32(crx[4:8]) != 3 {
		return nil, errors.New("not a CRX3 file")
	}
	n := binary.LittleEndian.Uint32(crx[8:12])
	if int(12+n) > len(crx) {
		return nil, errors.New("truncated CRX3 file")
	}
	return crx[12+n:], nil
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
	if _, err := os.Stat(filepath.Join(profileDir(), "WidevineCdm", st.Widevine, "manifest.json")); err != nil {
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
		progress("first run: getting the playback engine from Google (Chrome for Testing and Widevine, about 200 MB, once)")
	}
	if err := os.MkdirAll(profileDir(), 0o755); err != nil {
		return engineState{}, err
	}
	exe, version, err := installChrome(engineDir(), p, progress)
	if err != nil {
		return engineState{}, fmt.Errorf("could not get Chrome for Testing: %w", err)
	}
	wv, err := installWidevine(profileDir(), p, version, progress)
	if err != nil {
		return engineState{}, fmt.Errorf("could not get Widevine: %w", err)
	}
	st := engineState{Chrome: exe, ChromeVersion: version, Widevine: wv}
	data, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(engineStateFile(), data, 0o644); err != nil {
		return st, err
	}
	pruneOld(engineDir(), "chrome-", "chrome-"+version)
	pruneOld(filepath.Join(profileDir(), "WidevineCdm"), "", wv)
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

// rootFlags: Chrome refuses to start as root unless its sandbox is off
// (containers, CI). A normal user keeps the sandbox.
func rootFlags() []string {
	if os.Geteuid() == 0 {
		return []string{"--no-sandbox"}
	}
	return nil
}
