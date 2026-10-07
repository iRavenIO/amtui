package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeOSA records the scripts and answers from a queue, so the Music backend
// is tested on any OS without osascript.
type fakeOSA struct {
	scripts []string
	answers []string
	errs    []error
}

func (f *fakeOSA) run(lang, script string, argv ...string) (string, error) {
	f.scripts = append(f.scripts, script)
	var err error
	if len(f.errs) > 0 {
		err, f.errs = f.errs[0], f.errs[1:]
	}
	if err != nil {
		return "", err
	}
	if len(f.answers) == 0 {
		return "", nil
	}
	a := f.answers[0]
	f.answers = f.answers[1:]
	return a + "\n", nil
}

func newTestApp(f *fakeOSA) *musicApp {
	m := newMusicApp()
	m.run = f.run
	m.async = false
	m.open = func(string) error { return nil }
	return m
}

func TestOSAError(t *testing.T) {
	cases := []struct {
		in   string
		want error
	}{
		{"execution error: Not authorized to send Apple events to Music. (-1743)", errAutomation},
		{"execution error: Error: Error: An error occurred. (-1744)", errAutomation},
		{"execution error: Application isn't running. (-600)", errNotRunning},
	}
	for _, c := range cases {
		if got := osaError(c.in); !errors.Is(got, c.want) {
			t.Errorf("%q -> %v, want %v", c.in, got, c.want)
		}
	}
	got := osaError("execution error: Error: Can't get track 3. (-1728)\nmore")
	if got.Error() != "Error: Can't get track 3. (-1728)" {
		t.Errorf("plain error = %q", got)
	}
	if !strings.Contains(errAutomation.Error(), "Automation") {
		t.Error("the permission error must say where to allow it")
	}
}

func TestParsePlayerStateAndRepeat(t *testing.T) {
	for in, want := range map[string]int{"playing": 2, "paused": 3, "stopped": 4, "fast forwarding": 2,
		"kPSP": 2, "kPSp": 3, "kPSS": 4, "": 0, "weird": 0} {
		if got := parsePlayerState(in); got != want {
			t.Errorf("state %q = %d, want %d", in, got, want)
		}
	}
	for in, want := range map[string]int{"off": 0, "one": 1, "all": 2, "kRp1": 1, "kAll": 2, "kRp0": 0} {
		if got := parseRepeat(in); got != want {
			t.Errorf("repeat %q = %d, want %d", in, got, want)
		}
	}
}

func TestJXAScriptEmbedsArgs(t *testing.T) {
	s := jxaScript("return 1", map[string]string{"q": `a"b'</script>\`})
	if !strings.HasPrefix(s, "function run(){var A={") || !strings.Contains(s, `a\"b'`) {
		t.Errorf("args not embedded as a JS literal: %.120s", s)
	}
	if strings.Contains(s, "</script>") {
		t.Error("angle brackets must be escaped")
	}
}

// All scripts must at least parse as JavaScript.
func TestScriptsParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	bodies := map[string]string{"state": jsState, "probe": jsProbe, "queueLen": jsQueueLen, "lyrics": jsLyrics,
		"songs": jsSongs, "recent": jsRecent, "playlists": jsPlaylists, "albums": jsAlbums,
		"playlistTracks": jsPlaylistTracks, "albumTracks": jsAlbumTracks, "queue": jsQueue, "search": jsSearch,
		"playPlaylist": jsPlayPlaylist, "playAlbum": jsPlayAlbum, "playSongs": jsPlaySongs, "jump": jsJump,
		"toggle": jsToggle, "next": jsNext, "prev": jsPrev, "seek": jsSeek, "vol": jsVol, "shuffle": jsShuffle,
		"repeat": jsRepeat, "stop": jsStop}
	dir := t.TempDir()
	for name, body := range bodies {
		f := filepath.Join(dir, name+".js")
		os.WriteFile(f, []byte(jxaScript(body, nil)), 0o644)
		if out, err := exec.Command(node, "--check", f).CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

// Runs the real scripts against a stand-in for the Music scripting bridge.
func TestScriptsAgainstMock(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	const mock = `
function coll(rows, props){var c={};props.forEach(function(p){c[p]=function(){return rows.map(function(r){return r[p]})}});return c}
var rows=[
 {persistentID:'A1',name:'Alpha',artist:'Ann',album:'First',albumArtist:'Ann',duration:100,discNumber:1,trackNumber:2,playedDate:new Date(5)},
 {persistentID:'A2',name:'Beta',artist:'Ann',album:'First',albumArtist:'Ann',duration:200,discNumber:1,trackNumber:1,playedDate:new Date(9)},
 {persistentID:'B1',name:'Gamma',artist:'Bob',album:'Second',albumArtist:'',duration:50,discNumber:0,trackNumber:0,playedDate:null}];
var props=['persistentID','name','artist','album','albumArtist','duration','discNumber','trackNumber','playedDate'];
var tracks=coll(rows,props);
tracks.whose=function(q){var k=Object.keys(q)[0];return coll(rows.filter(function(r){return r[k]===q[k]}),props)};
var lp={tracks:tracks};
function Application(){return {libraryPlaylists:[lp],running:function(){return false}}}
`
	run := func(body string, args any) string {
		script := mock + jxaScript(body, args) + "\nconsole.log(run());"
		f := filepath.Join(t.TempDir(), "m.js")
		os.WriteFile(f, []byte(script), 0o644)
		out, err := exec.Command(node, f).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	var songs []Item
	json.Unmarshal([]byte(run(jsSongs, nil)), &songs)
	if len(songs) != 3 || songs[1].ID != "A2" || songs[1].Dur != 200 {
		t.Errorf("songs = %+v", songs)
	}
	var albums []Item
	json.Unmarshal([]byte(run(jsAlbums, nil)), &albums)
	if len(albums) != 2 || albums[0].Name != "First" || albums[0].Count != 2 || albums[1].Artist != "Bob" {
		t.Errorf("albums = %+v", albums)
	}
	var tr []Item
	json.Unmarshal([]byte(run(jsAlbumTracks, map[string]string{"id": albums[0].ID})), &tr)
	if len(tr) != 2 || tr[0].ID != "A2" {
		t.Errorf("album tracks should follow track numbers: %+v", tr)
	}
	var rec []Item
	json.Unmarshal([]byte(run(jsRecent, nil)), &rec)
	if len(rec) != 2 || rec[0].ID != "A2" {
		t.Errorf("recent should be newest first and skip never-played: %+v", rec)
	}
	var found struct{ Albums, Songs []Item }
	json.Unmarshal([]byte(run(jsSearch, map[string]string{"q": "BOB"})), &found)
	if len(found.Songs) != 1 || found.Songs[0].ID != "B1" || len(found.Albums) != 1 {
		t.Errorf("search = %+v", found)
	}
	if got := run(jsState, nil); got != `{"running":false}` {
		t.Errorf("state when Music is closed = %s", got)
	}
}

const runningState = `{"running":true,"state":"playing","pos":12.5,"vol":40,"shuffle":true,"repeat":"all",
 "np":{"id":"ABC123","name":"Song","artist":"Artist","album":"Album","dur":200.4,"index":3}}`

func TestStateMapping(t *testing.T) {
	f := &fakeOSA{answers: []string{runningState, "12", "none"}}
	m := newTestApp(f)
	m.artDir = t.TempDir()
	var st State
	if err := m.Call(&st, "state"); err != nil {
		t.Fatal(err)
	}
	if st.St != stPlaying || st.T != 12.5 || st.Vol != 0.4 || st.Shuffle != 1 || st.Repeat != 2 || st.Pos != 2 || st.Len != 12 || st.Dur != 200.4 {
		t.Errorf("state = %+v", st)
	}
	if st.Np == nil || st.Np.ID != "ABC123" || st.Np.Dur != 200 || st.Np.Art != "" {
		t.Errorf("np = %+v", st.Np)
	}
	// Same track again: one script only, the extras are not fetched twice.
	f.answers = []string{runningState}
	n := len(f.scripts)
	m.Call(&st, "state")
	if len(f.scripts)-n != 1 {
		t.Errorf("a second poll ran %d scripts", len(f.scripts)-n)
	}
}

func TestStateCoverFile(t *testing.T) {
	dir := t.TempDir()
	f := &fakeOSA{answers: []string{runningState, "12", "ok", runningState}}
	m := newTestApp(f)
	m.artDir = dir
	var st State
	m.Call(&st, "state")
	m.Call(&st, "state")
	if want := filepath.Join(dir, "art-ABC123.img"); st.Np.Art != want {
		t.Errorf("art = %q, want %q", st.Np.Art, want)
	}
}

func TestStateMusicClosed(t *testing.T) {
	m := newTestApp(&fakeOSA{answers: []string{`{"running":false}`}})
	var st State
	if err := m.Call(&st, "state"); err != nil || st.Np != nil || !st.Auth {
		t.Errorf("st=%+v err=%v", st, err)
	}
}

func TestRelaunchWhenMusicWentAway(t *testing.T) {
	f := &fakeOSA{errs: []error{errNotRunning, nil}, answers: []string{"true"}}
	m := newTestApp(f)
	launched := 0
	m.launch = func() error { launched++; return nil }
	if err := m.Call(nil, "toggle"); err != nil || launched != 1 || len(f.scripts) != 2 {
		t.Errorf("err=%v launched=%d scripts=%d", err, launched, len(f.scripts))
	}
}

func TestAutomationErrorSurfaces(t *testing.T) {
	m := newTestApp(&fakeOSA{errs: []error{errAutomation}})
	if err := m.Call(nil, "next"); !errors.Is(err, errAutomation) {
		t.Errorf("err = %v", err)
	}
}

func TestActionArguments(t *testing.T) {
	f := &fakeOSA{answers: []string{"true", "true", "true"}}
	m := newTestApp(f)
	m.Call(nil, "seek", -10)
	m.Call(nil, "vol", 0.05)
	m.Call(nil, "jump", 4)
	for i, want := range []string{`{"d":-10}`, `{"d":0.05}`, `{"i":4}`} {
		if !strings.Contains(f.scripts[i], "var A="+want+";") {
			t.Errorf("script %d lacks args %s: %.80s", i, want, f.scripts[i])
		}
	}
}

func TestRepeatCycles(t *testing.T) {
	f := &fakeOSA{answers: []string{`{"running":true,"state":"playing","repeat":"one"}`, "true"}}
	m := newTestApp(f)
	m.Call(nil, "repeat")
	if !strings.Contains(f.scripts[1], `{"mode":"all"}`) {
		t.Errorf("one should go to all: %.100s", f.scripts[1])
	}
}

func TestPlaySongsWindow(t *testing.T) {
	f := &fakeOSA{answers: []string{"true"}}
	m := newTestApp(f)
	var ids []string
	for i := 0; i < 250; i++ {
		ids = append(ids, "ID"+string(rune('A'+i%26)))
	}
	if err := m.Call(nil, "playSongs", ids, 0); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(f.scripts[0], `"ID`); got != maxQueue {
		t.Errorf("queued %d songs, want %d", got, maxQueue)
	}
}

func TestCatalogItemsOpenInMusic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			if r.URL.Query().Get("entity") == "album" {
				w.Write([]byte(`{"results":[{"wrapperType":"collection","collectionId":7,"collectionName":"LP","artistName":"Art","trackCount":9,"collectionViewUrl":"https://music.apple.com/us/album/lp/7"}]}`))
				return
			}
			w.Write([]byte(`{"results":[{"wrapperType":"track","trackId":42,"trackName":"Hit","artistName":"Art","collectionName":"LP","trackTimeMillis":181000,"trackViewUrl":"https://music.apple.com/us/album/lp/7?i=42&uo=4"}]}`))
		case "/lookup":
			w.Write([]byte(`{"results":[{"wrapperType":"collection","collectionId":7},{"wrapperType":"track","trackId":42,"trackName":"Hit","artistName":"Art","trackViewUrl":"https://music.apple.com/us/album/lp/7?i=42"}]}`))
		}
	}))
	defer srv.Close()

	f := &fakeOSA{answers: []string{`{"albums":[{"id":"x","type":"library-albums","name":"Mine"}],"songs":[]}`}}
	m := newTestApp(f)
	m.itunes = srv.URL
	var opened string
	m.open = func(u string) error { opened = u; return nil }

	var items []Item
	if err := m.Call(&items, "search", "hit"); err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].ID != "x" || items[1].ID != "cat:42" || items[1].Dur != 181 || !strings.Contains(items[1].Album, "Apple Music") || items[2].Type != "albums" {
		t.Fatalf("items = %+v", items)
	}
	err := m.Call(nil, "playSongs", []string{"cat:42"}, 0)
	var n notice
	if !errors.As(err, &n) || opened != "music://music.apple.com/us/album/lp/7?i=42&uo=4" {
		t.Errorf("err=%v opened=%q", err, opened)
	}
	if got := flashText(err); strings.HasPrefix(got, "error:") {
		t.Errorf("a notice must not look like an error: %q", got)
	}
	var tracks []Item
	if err := m.Call(&tracks, "tracks", "albums", "cat:7"); err != nil || len(tracks) != 1 || tracks[0].ID != "cat:42" {
		t.Errorf("tracks=%+v err=%v", tracks, err)
	}
}

func TestSearchOfflineKeepsLibrary(t *testing.T) {
	f := &fakeOSA{answers: []string{`{"albums":[],"songs":[{"id":"S1","type":"songs","name":"Mine"}]}`}}
	m := newTestApp(f)
	m.itunes = "http://127.0.0.1:1"
	var items []Item
	if err := m.Call(&items, "search", "mine"); err != nil || len(items) != 1 {
		t.Errorf("items=%+v err=%v", items, err)
	}
}

func TestTrackLyrics(t *testing.T) {
	m := newTestApp(&fakeOSA{answers: []string{`"line one\nline two"`}})
	if got := m.TrackLyrics(Item{ID: "ABC"}); got != "line one\nline two" {
		t.Errorf("lyrics = %q", got)
	}
}

func TestPlainLyrics(t *testing.T) {
	got := plainLyrics("one\r\ntwo\n\n\nthree\n")
	if len(got) != 3 || got[0].Stanza || got[1].Stanza || !got[2].Stanza || got[2].Text != "three" {
		t.Errorf("lines = %+v", got)
	}
	if plainLyrics("  \n") != nil {
		t.Error("blank text has no lines")
	}
}

func TestMusicURLAndSixelNames(t *testing.T) {
	if musicURL("https://music.apple.com/us/album/x/1") != "music://music.apple.com/us/album/x/1" {
		t.Error("musicURL")
	}
	for _, c := range []struct {
		term, prog string
		want       bool
	}{{"foot", "", true}, {"foot-direct", "", true}, {"xterm-256color", "iTerm.app", true},
		{"xterm-256color", "WezTerm", true}, {"xterm-ghostty", "ghostty", false}, {"xterm-256color", "Apple_Terminal", false}} {
		if got := sixelByName(c.term, c.prog); got != c.want {
			t.Errorf("%s/%s = %v", c.term, c.prog, got)
		}
	}
}

func TestFetchLyricsFromMusicApp(t *testing.T) {
	// Without LRCLIB reachable the Music text must still be used, spread over the song.
	lrcClient.Transport = roundTripFail{}
	defer func() { lrcClient.Transport = nil }()
	m := newTestApp(&fakeOSA{answers: []string{`"hello there\ngeneral kenobi"`}})
	lines, src := fetchLyrics(m, Item{ID: "ABC", Name: "S", Artist: "A", Dur: 100})
	if len(lines) != 2 || src != srcEstimated || lines[1].At <= lines[0].At {
		t.Errorf("lines=%+v src=%q", lines, src)
	}
}

type roundTripFail struct{}

func (roundTripFail) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("offline")
}
