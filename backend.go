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
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

// The playback engine, on macOS and Linux alike, is Chrome for Testing
// running music.apple.com with the Widevine CDM (engine.go sets both up);
// Apple's MusicKit JS inside that page does the DRM playback. We drive it
// over the Chrome DevTools Protocol, bound to 127.0.0.1 only.

const debugPort = 9333

func profileDir() string { return filepath.Join(dataDir(), "chromium") }

type cdpBackend struct {
	ws      *websocket.Conn
	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan cdpReply
	dead    chan struct{}
}

type cdpReply struct {
	result json.RawMessage
	err    error
}

type cdpTarget struct {
	Type  string `json:"type"`
	URL   string `json:"url"`
	WSURL string `json:"webSocketDebuggerUrl"`
}

var httpc = &http.Client{Timeout: 2 * time.Second}

func browserUp() bool {
	resp, err := httpc.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", debugPort))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// startBrowser launches the engine detached from the TUI, so music keeps
// playing after the TUI quits.
func startBrowser(headless bool) (*exec.Cmd, error) {
	st, err := setupEngine(false, printProgress)
	if err != nil {
		return nil, err
	}
	// Widevine is the copy inside Chrome for Testing; component updates
	// would only download another one into the profile.
	args := append(platformFlags(),
		"--user-data-dir="+profileDir(),
		"--disable-component-update",
		"--autoplay-policy=no-user-gesture-required",
		fmt.Sprintf("--remote-debugging-port=%d", debugPort),
		"--remote-debugging-address=127.0.0.1",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-timer-throttling",
		"--disable-renderer-backgrounding",
		"--disable-backgrounding-occluded-windows",
	)
	if headless {
		args = append(args, "--headless=new", "https://music.apple.com/")
	} else {
		args = append(args, "--app=https://music.apple.com/")
	}
	logf, _ := os.OpenFile(filepath.Join(dataDir(), "engine.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	cmd := exec.Command(st.Chrome, args...)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// closeBrowser asks the engine to exit through the browser-level CDP endpoint.
func closeBrowser() {
	resp, err := httpc.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", debugPort))
	if err != nil {
		return
	}
	var v struct {
		WSURL string `json:"webSocketDebuggerUrl"`
	}
	json.NewDecoder(resp.Body).Decode(&v)
	resp.Body.Close()
	ws, _, err := websocket.DefaultDialer.Dial(v.WSURL, nil)
	if err != nil {
		return
	}
	ws.WriteJSON(map[string]any{"id": 1, "method": "Browser.close"})
	ws.Close()
	for i := 0; i < 50 && browserUp(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
}

func connect() (*cdpBackend, error) {
	resp, err := httpc.Get(fmt.Sprintf("http://127.0.0.1:%d/json", debugPort))
	if err != nil {
		return nil, err
	}
	var targets []cdpTarget
	err = json.NewDecoder(resp.Body).Decode(&targets)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	var url string
	for _, t := range targets {
		if t.Type == "page" && strings.Contains(t.URL, "music.apple.com") {
			url = t.WSURL
			break
		}
	}
	if url == "" {
		return nil, errors.New("no music.apple.com page in the engine")
	}
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		return nil, err
	}
	b := &cdpBackend{ws: ws, pending: map[int64]chan cdpReply{}, dead: make(chan struct{})}
	go b.readLoop()
	return b, nil
}

func (b *cdpBackend) readLoop() {
	defer close(b.dead)
	for {
		_, data, err := b.ws.ReadMessage()
		if err != nil {
			b.mu.Lock()
			for id, ch := range b.pending {
				ch <- cdpReply{err: errors.New("engine connection lost")}
				delete(b.pending, id)
			}
			b.mu.Unlock()
			return
		}
		var m struct {
			ID     int64           `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &m) != nil || m.ID == 0 {
			continue
		}
		b.mu.Lock()
		ch := b.pending[m.ID]
		delete(b.pending, m.ID)
		b.mu.Unlock()
		if ch == nil {
			continue
		}
		if m.Error != nil {
			ch <- cdpReply{err: errors.New(m.Error.Message)}
		} else {
			ch <- cdpReply{result: m.Result}
		}
	}
}

func (b *cdpBackend) eval(expr string, timeout time.Duration) (json.RawMessage, error) {
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	ch := make(chan cdpReply, 1)
	b.pending[id] = ch
	b.mu.Unlock()

	b.writeMu.Lock()
	err := b.ws.WriteJSON(map[string]any{
		"id":     id,
		"method": "Runtime.evaluate",
		"params": map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true},
	})
	b.writeMu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		var out struct {
			Result struct {
				Value json.RawMessage `json:"value"`
			} `json:"result"`
			Exception *struct {
				Text      string `json:"text"`
				Exception struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if err := json.Unmarshal(r.result, &out); err != nil {
			return nil, err
		}
		if out.Exception != nil {
			msg := out.Exception.Exception.Description
			if msg == "" {
				msg = out.Exception.Text
			}
			return nil, errors.New(strings.SplitN(msg, "\n", 2)[0])
		}
		return out.Result.Value, nil
	case <-time.After(timeout):
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, errors.New("engine timed out")
	}
}

// Call runs window.__amt.<fn>(args...) in the page, installing the bridge
// first if the page has (re)loaded since the last call.
func (b *cdpBackend) Call(out any, fn string, args ...any) error {
	if args == nil {
		args = []any{}
	}
	a, _ := json.Marshal(args)
	raw, err := b.eval(bridgeJS+";window.__amt."+fn+"(..."+string(a)+")", 30*time.Second)
	if err != nil {
		return err
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (b *cdpBackend) Close() { b.ws.Close() }

// ensureEngine starts the engine if needed and waits for MusicKit to load.
func ensureEngine() (Player, bool, error) {
	os.MkdirAll(dataDir(), 0o755)
	if !browserUp() {
		if _, err := startBrowser(true); err != nil {
			return nil, false, err
		}
	}
	deadline := time.Now().Add(45 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		b, err := connect()
		if err == nil {
			var ok bool
			if err = b.Call(&ok, "ready"); err == nil && ok {
				var auth bool
				err = b.Call(&auth, "authorized")
				if err == nil {
					return b, auth, nil
				}
			}
			b.Close()
		}
		lastErr = err
		time.Sleep(500 * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = errors.New("MusicKit did not load")
	}
	return nil, false, fmt.Errorf("engine not ready: %w", lastErr)
}

// statusPlayer connects to a running engine for `amtui status`, or returns nil
// when there is none. It never starts the engine.
func statusPlayer() Player {
	if !browserUp() {
		return nil
	}
	b, err := connect()
	if err != nil {
		return nil
	}
	return b
}

// stopEngine stops playback and shuts the hidden browser down.
func stopEngine() {
	if !browserUp() {
		return
	}
	if b, err := connect(); err == nil {
		b.Call(nil, "stop")
		b.Close()
	}
	closeBrowser()
}

// signIn opens a visible window on music.apple.com and waits until Apple
// Music says the user is signed in, then closes it. It returns false when
// the window was closed first, or after 15 minutes.
func signIn() bool {
	if browserUp() {
		closeBrowser()
	}
	cmd, err := startBrowser(false)
	if err != nil {
		fail(err)
	}
	fmt.Println("amtui: Apple Music is open in a window. Sign in there; it closes by itself once you are in.")
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	misses := 0
	for deadline := time.Now().Add(15 * time.Minute); time.Now().Before(deadline); {
		select {
		case <-exited:
			return false
		case <-time.After(2 * time.Second):
		}
		b, err := connect()
		if err != nil {
			// On macOS closing the last window leaves Chrome running with no
			// page; a few misses in a row mean the user closed it.
			misses++
			if misses >= 3 && browserUp() {
				closeBrowser()
				return false
			}
			continue
		}
		misses = 0
		var auth bool
		err = b.Call(&auth, "authorized")
		b.Close()
		if err == nil && auth {
			closeBrowser()
			return true
		}
	}
	closeBrowser()
	return false
}

// signedIn starts the engine if needed and asks Apple Music.
func signedIn() bool {
	p, auth, err := ensureEngine()
	if err != nil {
		fail(err)
	}
	p.Close()
	return auth
}

func login() {
	if signIn() {
		fmt.Println("Signed in. Run: amtui")
		return
	}
	fmt.Println("Not signed in: the window was closed. Run amtui login to try again.")
}

// logout forgets the sign-in: it stops the engine and deletes the browser
// profile the Apple Music session lives in. The next `amtui login` then
// starts from a clean page, which is how to switch to another account.
func logout() {
	stopEngine()
	if err := os.RemoveAll(profileDir()); err != nil {
		fail(err)
	}
	fmt.Println("Signed out. Run: amtui login")
}
