package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// amtui doctor: set up the playback engine in a scratch folder and prove it
// can do protected playback, without touching the real profile. It loads
// music.apple.com and asks Widevine for a licence challenge, which only
// happens when the CDM is really loaded and working.

const doctorPort = 9334

// A public Widevine test PSSH (Google's "widevine_test" content).
const testPSSH = "AAAAW3Bzc2gAAAAA7e+LqXnWSs6jyCfc1R0h7QAAADsIARIQ62dqu8s0Xpa7z2FmMPGj2hoNd2lkZXZpbmVfdGVzdCIQZmtqM2xqYVNkZmFsa3IzaioCSEQyAA=="

const doctorJS = `(async()=>{
 const r={ua:navigator.userAgent, page:location.href, musickit:!!window.MusicKit,
   aac:window.MediaSource?MediaSource.isTypeSupported('audio/mp4; codecs="mp4a.40.2"'):false};
 try{
  const a=await navigator.requestMediaKeySystemAccess('com.widevine.alpha',[{initDataTypes:['cenc'],
    audioCapabilities:[{contentType:'audio/mp4; codecs="mp4a.40.2"'}]}]);
  r.keySystem=a.keySystem;
  const keys=await a.createMediaKeys(); const s=keys.createSession();
  const pssh=Uint8Array.from(atob('` + testPSSH + `'),c=>c.charCodeAt(0));
  r.challengeBytes=await new Promise((res,rej)=>{
   s.addEventListener('message',e=>res(e.message.byteLength));
   setTimeout(()=>rej(new Error('no licence challenge within 15s')),15000);
   s.generateRequest('cenc',pssh).catch(rej);
  });
 }catch(e){r.error=String(e)}
 return r;
})()`

func doctor() error {
	p, err := currentEnginePlatform()
	if err != nil {
		return err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	base := filepath.Join(cache, "amtui-doctor")
	profile := filepath.Join(base, "profile")
	os.MkdirAll(profile, 0o755)
	say := func(s string) { fmt.Println("  " + s) }

	fmt.Println("amtui doctor: playback engine test with a scratch profile in", base)
	// The browser is shared with the real engine; only the profile is scratch.
	exe, chromeVersion, err := installChrome(engineDir(), p, say)
	if err != nil {
		return fmt.Errorf("Chrome for Testing: %w", err)
	}
	if v := os.Getenv("AMTUI_DOCTOR_EXE"); v != "" {
		exe, chromeVersion = v, "custom ("+filepath.Base(v)+")"
	}
	say("browser: Chrome for Testing " + chromeVersion)
	if err := ensureLibs(exe, say); err != nil {
		return err
	}
	say("Widevine (inside the browser): " + bundledWidevine(exe))

	logPath := filepath.Join(base, "browser.log")
	logf, _ := os.Create(logPath)
	// AMTUI_DOCTOR_EXE and AMTUI_DOCTOR_HEADLESS=0 let a different browser,
	// or a visible one, be tested by hand.
	flags := append(platformFlags(),
		"--user-data-dir="+profile,
		"--no-first-run", "--no-default-browser-check",
		"--autoplay-policy=no-user-gesture-required",
		fmt.Sprintf("--remote-debugging-port=%d", doctorPort),
		"--remote-debugging-address=127.0.0.1",
		"https://music.apple.com/")
	switch os.Getenv("AMTUI_DOCTOR_UPDATE") {
	case "0": // off, even where the platform would allow it
	case "1": // on, even where the platform would turn it off
	default:
		flags = append(flags, componentUpdateFlags()...)
	}
	if os.Getenv("AMTUI_DOCTOR_HEADLESS") != "0" {
		flags = append(flags, "--headless=new")
	}
	cmd := exec.Command(exe, flags...)
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting the browser: %w (log: %s)", err, logPath)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()

	// The CDM can take a moment to register; retry until it answers.
	var res map[string]any
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(3 * time.Second)
		res, err = doctorEval(doctorJS)
		if err == nil && res["challengeBytes"] != nil && res["musickit"] == true {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("talking to the browser: %w\nlast lines of %s:\n%s", err, logPath, tail(logPath, 15))
	}
	for _, k := range []string{"page", "musickit", "aac", "keySystem", "challengeBytes", "error", "ua"} {
		if v, ok := res[k]; ok {
			say(fmt.Sprintf("%-15s %v", k+":", v))
		}
	}
	if res["challengeBytes"] == nil || res["aac"] != true || res["musickit"] != true {
		return errors.New("FAIL: the engine cannot play Apple Music here (log: " + logPath + ")")
	}
	fmt.Println("PASS: Widevine produced a licence challenge, AAC is supported and MusicKit loaded")
	return nil
}

func doctorEval(expr string) (map[string]any, error) {
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Get(fmt.Sprintf("http://127.0.0.1:%d/json", doctorPort))
	if err != nil {
		return nil, err
	}
	var targets []struct {
		Type, URL string
		WS        string `json:"webSocketDebuggerUrl"`
	}
	json.NewDecoder(resp.Body).Decode(&targets)
	resp.Body.Close()
	ws := ""
	for _, t := range targets {
		if t.Type == "page" && strings.Contains(t.URL, "apple.com") {
			ws = t.WS
		}
	}
	if ws == "" {
		return nil, errors.New("music.apple.com is not open yet")
	}
	c, _, err := websocket.DefaultDialer.Dial(ws, nil)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(30 * time.Second))
	if err := c.WriteJSON(map[string]any{"id": 1, "method": "Runtime.evaluate",
		"params": map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true}}); err != nil {
		return nil, err
	}
	for {
		var m struct {
			ID     int `json:"id"`
			Result struct {
				Result struct {
					Value map[string]any `json:"value"`
				} `json:"result"`
			} `json:"result"`
		}
		if err := c.ReadJSON(&m); err != nil {
			return nil, err
		}
		if m.ID == 1 {
			return m.Result.Result.Value, nil
		}
	}
}

func tail(path string, n int) string {
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
