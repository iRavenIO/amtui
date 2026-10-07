package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// The macOS backend: the Music app itself plays the music and amtui drives it
// through osascript. Everything that is not the actual process spawning lives
// here, behind small function fields, so it can be tested on any OS. The
// spawning is in backend_darwin.go.
//
// State is polled with ONE script per tick that returns JSON. Slower things
// (queue length, cover art) are fetched once per track, in the background.
//
// Limits worth knowing:
//   - Music has no album objects, so albums are built from the library songs.
//   - Songs from a flat list are played through a playlist called "amtui queue"
//     (capped at maxQueue songs); Music offers no other way to queue a custom
//     list from a script.
//   - Catalog results (iTunes Search API) cannot be queued: they are opened in
//     Music with a music:// link, and Music decides what happens next.

const (
	queueName = "amtui queue"
	maxQueue  = 100
)

var (
	errAutomation = errors.New("macOS has not allowed this terminal to control the Music app. " +
		"Open System Settings > Privacy & Security > Automation, switch on \"Music\" under the terminal app " +
		"you run amtui in, then start amtui again. If macOS never asked, `tccutil reset AppleEvents` makes it ask again")
	errNotRunning = errors.New("the Music app is not running")
)

// osaError turns osascript's stderr into an error the user can act on.
func osaError(stderr string) error {
	s := strings.TrimSpace(stderr)
	l := strings.ToLower(s)
	switch {
	case strings.Contains(s, "-1743") || strings.Contains(s, "-1744") || strings.Contains(l, "not authorized"):
		return errAutomation
	case strings.Contains(s, "(-600)") || strings.Contains(l, "isn't running") || strings.Contains(l, "isn’t running"):
		return errNotRunning
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimPrefix(s, "execution error: ")
	if s == "" {
		s = "osascript failed"
	}
	return errors.New(s)
}

type trackExtra struct {
	art string // cover image file, "" until it is written
	len int    // songs in the current playlist
}

type musicApp struct {
	run    func(lang, script string, argv ...string) (string, error)
	open   func(url string) error
	launch func() error
	artDir string
	itunes string // base URL of the iTunes Search API
	async  bool   // fetch per-track extras in the background
	lite   bool   // skip the extras (cover, queue length), e.g. for `amtui status`

	mu      sync.Mutex
	extraID string
	extra   trackExtra
	catalog map[string]string // "cat:<id>" -> page to open in Music
}

func newMusicApp() *musicApp {
	return &musicApp{itunes: "https://itunes.apple.com", async: true, catalog: map[string]string{}}
}

func (m *musicApp) Close() {}

// ---------- scripts ----------

// jxaHelpers is shared by every JXA script below.
const jxaHelpers = `var M=Application('Music');
function lib(){return M.libraryPlaylists[0]}
function mk(id,type,name,artist,album,dur,count){return {id:id,type:type,name:name||'',artist:artist||'',album:album||'',dur:Math.round(dur||0),art:'',cid:'',count:count||0}}
function songs(T,max){var id=T.persistentID(),n=T.name(),ar=T.artist(),al=T.album(),du=T.duration(),out=[];
 for(var i=0;i<id.length&&i<max;i++)out.push(mk(id[i],'songs',n[i],ar[i],al[i],du[i]));return out}
function albumList(keep,max){var T=lib().tracks,al=T.album(),aa=T.albumArtist(),ar=T.artist(),seen={},out=[];
 for(var i=0;i<al.length;i++){var a=al[i];if(!a)continue;var who=aa[i]||ar[i]||'';if(keep&&!keep(a,who))continue;
  var key=who+'\u0001'+a,e=seen[key];if(!e){e=seen[key]=mk(key,'library-albums',a,who,'',0,0);out.push(e)}e.count++}
 out.sort(function(x,y){return x.name.localeCompare(y.name)});return out.slice(0,max)}
function albumTracks(key){var p=key.split('\u0001'),who=p[0],alb=p.slice(1).join('\u0001'),T=lib().tracks.whose({album:alb}),
 id=T.persistentID(),n=T.name(),ar=T.artist(),aa=T.albumArtist(),du=T.duration(),dn=T.discNumber(),tn=T.trackNumber(),out=[];
 for(var i=0;i<id.length;i++){if((aa[i]||ar[i]||'')!==who)continue;var r=mk(id[i],'songs',n[i],ar[i],alb,du[i]);r.k=(dn[i]||1)*10000+(tn[i]||0);out.push(r)}
 out.sort(function(x,y){return x.k-y.k});return out}
function userPlaylist(id){var r=M.userPlaylists.whose({persistentID:id})();if(!r.length)throw new Error('playlist not found');return r[0]}
function playIds(ids,start){var L=lib(),all=L.tracks.persistentID(),pos={};for(var i=0;i<all.length;i++)pos[all[i]]=i;
 var old=M.userPlaylists.whose({name:A.name})();for(var j=old.length-1;j>=0;j--)M.delete(old[j]);
 M.userPlaylists.push(M.UserPlaylist({name:A.name}));var pl=M.userPlaylists.byName(A.name),made=0;
 for(var k=0;k<ids.length;k++){var at=pos[ids[k]];if(at===undefined)continue;M.duplicate(L.tracks[at],{to:pl});made++}
 if(!made)throw new Error('those songs are not in your library, so Music cannot queue them');
 if(start>0&&start<made)M.play(pl.tracks[start]);else M.play(pl);return true}
`

func jxaScript(body string, args any) string {
	a, _ := json.Marshal(args)
	return "function run(){var A=" + string(a) + ";" + jxaHelpers + body + "}"
}

const (
	jsState = `if(!M.running())return JSON.stringify({running:false});
function g(f,d){try{var v=f();return v===undefined?d:v}catch(e){return d}}
var o={running:true};
o.state=String(g(function(){return M.playerState()},'stopped'));
o.pos=g(function(){return M.playerPosition()},0);
o.vol=g(function(){return M.soundVolume()},0);
o.shuffle=g(function(){return M.shuffleEnabled()},false);
o.repeat=String(g(function(){return M.songRepeat()},'off'));
o.np=g(function(){var t=M.currentTrack;return {id:t.persistentID(),name:t.name(),artist:t.artist(),album:t.album(),
 dur:t.duration(),index:g(function(){return t.index()},0)}},null);
return JSON.stringify(o)`
	jsProbe    = `return JSON.stringify(M.version())`
	jsQueueLen = `return JSON.stringify(M.currentPlaylist().tracks.name().length)`
	jsLyrics   = `try{var t=M.currentTrack;if(t.persistentID()!==A.id)return JSON.stringify('');return JSON.stringify(t.lyrics()||'')}catch(e){return JSON.stringify('')}`
	jsSongs    = `return JSON.stringify(songs(lib().tracks,3000))`
	jsRecent   = `var T=lib().tracks,d=T.playedDate(),idx=[];
for(var i=0;i<d.length;i++)if(d[i])idx.push(i);
idx.sort(function(a,b){return d[b]-d[a]});idx=idx.slice(0,30);
var id=T.persistentID(),n=T.name(),ar=T.artist(),al=T.album(),du=T.duration();
return JSON.stringify(idx.map(function(i){return mk(id[i],'songs',n[i],ar[i],al[i],du[i])}))`
	jsPlaylists = `var P=M.userPlaylists,id=P.persistentID(),n=P.name(),k=P.specialKind(),out=[];
for(var i=0;i<id.length;i++){if(String(k[i]).toLowerCase().indexOf('folder')>=0)continue;out.push(mk(id[i],'library-playlists',n[i]))}
return JSON.stringify(out)`
	jsAlbums         = `return JSON.stringify(albumList(null,2000))`
	jsPlaylistTracks = `return JSON.stringify(songs(userPlaylist(A.id).tracks,3000))`
	jsAlbumTracks    = `return JSON.stringify(albumTracks(A.id))`
	jsQueue          = `var pl=M.currentPlaylist(),idx=M.currentTrack.index(),T=pl.tracks,all=songs(T,100000);
return JSON.stringify(all.slice(Math.max(0,idx-1),Math.max(0,idx-1)+200))`
	jsSearch = `var q=A.q.toLowerCase();function has(s){return (s||'').toLowerCase().indexOf(q)>=0}
var T=lib().tracks,id=T.persistentID(),n=T.name(),ar=T.artist(),al=T.album(),du=T.duration(),out=[];
for(var i=0;i<id.length&&out.length<40;i++)if(has(n[i])||has(ar[i])||has(al[i]))out.push(mk(id[i],'songs',n[i],ar[i],al[i],du[i]));
return JSON.stringify({albums:albumList(function(a,w){return has(a)||has(w)},10),songs:out})`
	jsPlayPlaylist = `var pl=userPlaylist(A.id);if(A.start>0)M.play(pl.tracks[A.start]);else M.play(pl);return 'true'`
	jsPlayAlbum    = `var ids=albumTracks(A.id).map(function(t){return t.id});return JSON.stringify(playIds(ids.slice(A.start,A.start+A.max),0))`
	jsPlaySongs    = `return JSON.stringify(playIds(A.ids,0))`
	jsJump         = `var pl=M.currentPlaylist(),idx=M.currentTrack.index();M.play(pl.tracks[idx-1+A.i]);return 'true'`
	jsToggle       = `M.playpause();return 'true'`
	jsNext         = `M.nextTrack();return 'true'`
	jsPrev         = `if(M.playerPosition()>3)M.playerPosition=0;else M.previousTrack();return 'true'`
	jsSeek         = `var d=M.currentTrack.duration();M.playerPosition=Math.max(0,Math.min(d-1,M.playerPosition()+A.d));return 'true'`
	jsVol          = `M.soundVolume=Math.max(0,Math.min(100,Math.round(M.soundVolume()+A.d*100)));return JSON.stringify(M.soundVolume())`
	jsShuffle      = `M.shuffleEnabled=!M.shuffleEnabled();return 'true'`
	jsRepeat       = `M.songRepeat=A.mode;return 'true'`
	jsStop         = `if(M.running())M.stop();return 'true'`
)

// asArtwork writes the current track's cover (the raw JPEG/PNG bytes) to argv 1.
const asArtwork = `on run argv
	set p to item 1 of argv
	tell application "Music"
		if (count of artworks of current track) is 0 then return "none"
		set d to raw data of artwork 1 of current track
	end tell
	set f to open for access (POSIX file p) with write permission
	try
		set eof f to 0
		write d to f
		close access f
	on error e
		try
			close access f
		end try
		error e
	end try
	return "ok"
end run`

// ---------- running scripts ----------

// jxa runs a JXA body and decodes its JSON result into out (nil to ignore).
// If Music went away mid-call it is launched and the call retried once.
func (m *musicApp) jxa(body string, args, out any) error {
	script := jxaScript(body, args)
	res, err := m.run("JavaScript", script)
	if errors.Is(err, errNotRunning) && m.launch != nil {
		if err = m.launch(); err == nil {
			res, err = m.run("JavaScript", script)
		}
	}
	if err != nil {
		return err
	}
	res = strings.TrimSpace(res)
	if out == nil || res == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(res), out); err != nil {
		return fmt.Errorf("unexpected answer from Music: %.80s", res)
	}
	return nil
}

// ---------- state ----------

type osaState struct {
	Running bool    `json:"running"`
	State   string  `json:"state"`
	Pos     float64 `json:"pos"`
	Vol     float64 `json:"vol"`
	Shuffle bool    `json:"shuffle"`
	Repeat  string  `json:"repeat"`
	Np      *struct {
		ID     string  `json:"id"`
		Name   string  `json:"name"`
		Artist string  `json:"artist"`
		Album  string  `json:"album"`
		Dur    float64 `json:"dur"`
		Index  int     `json:"index"`
	} `json:"np"`
}

// parsePlayerState maps Music's player state to the codes the UI uses
// (2 playing, 3 paused, 4 stopped). It accepts the readable names and the
// four-letter AppleScript codes.
func parsePlayerState(s string) int {
	switch s {
	case "kPSP", "kPSF", "kPSR":
		return stPlaying
	case "kPSp":
		return 3
	case "kPSS":
		return 4
	}
	l := strings.ToLower(s)
	switch {
	case strings.Contains(l, "play") || strings.Contains(l, "forward") || strings.Contains(l, "rewind"):
		return stPlaying
	case strings.Contains(l, "paus"):
		return 3
	case strings.Contains(l, "stop"):
		return 4
	}
	return 0
}

// parseRepeat maps Music's song repeat to the UI's 0 off, 1 one, 2 all.
func parseRepeat(s string) int {
	l := strings.ToLower(s)
	switch {
	case s == "kRp1" || strings.Contains(l, "one"):
		return 1
	case s == "kAll" || strings.Contains(l, "all"):
		return 2
	}
	return 0
}

func toState(o osaState, ex trackExtra) State {
	st := State{Auth: true}
	if !o.Running {
		return st
	}
	st.St = parsePlayerState(o.State)
	st.T = o.Pos
	st.Vol = o.Vol / 100
	if o.Shuffle {
		st.Shuffle = 1
	}
	st.Repeat = parseRepeat(o.Repeat)
	if np := o.Np; np != nil && np.ID != "" {
		st.Np = &Item{ID: np.ID, Type: "songs", Name: np.Name, Artist: np.Artist, Album: np.Album, Dur: int(np.Dur + 0.5), Art: ex.art}
		st.Dur = np.Dur
		if np.Index > 0 {
			st.Pos = np.Index - 1
		}
		st.Len = ex.len
	}
	return st
}

var reHexID = regexp.MustCompile(`^[0-9A-Fa-f]+$`)

func (m *musicApp) state() (State, error) {
	var o osaState
	if err := m.jxa(jsState, nil, &o); err != nil {
		return State{}, err
	}
	m.mu.Lock()
	if !m.lite && o.Np != nil && o.Np.ID != "" && o.Np.ID != m.extraID {
		m.extraID, m.extra = o.Np.ID, trackExtra{}
		if m.async {
			go m.loadExtras(o.Np.ID)
		} else {
			m.mu.Unlock()
			m.loadExtras(o.Np.ID)
			m.mu.Lock()
		}
	}
	ex := m.extra
	m.mu.Unlock()
	return toState(o, ex), nil
}

// loadExtras fetches what is too slow for every tick: the cover and the
// length of the current playlist.
func (m *musicApp) loadExtras(id string) {
	var ex trackExtra
	m.jxa(jsQueueLen, nil, &ex.len)
	if m.artDir != "" && reHexID.MatchString(id) {
		os.MkdirAll(m.artDir, 0o755)
		path := filepath.Join(m.artDir, "art-"+id+".img")
		if out, err := m.run("", asArtwork, path); err == nil && strings.TrimSpace(out) == "ok" {
			ex.art = path
			old, _ := filepath.Glob(filepath.Join(m.artDir, "art-*.img"))
			for _, f := range old {
				if f != path {
					os.Remove(f)
				}
			}
		}
	}
	m.mu.Lock()
	if m.extraID == id {
		m.extra = ex
	}
	m.mu.Unlock()
}

// TrackLyrics returns the words Music has for the playing song, or "".
func (m *musicApp) TrackLyrics(it Item) string {
	var s string
	if m.jxa(jsLyrics, map[string]string{"id": it.ID}, &s) != nil {
		return ""
	}
	return s
}

// ---------- Call ----------

func fill(out, v any) error {
	if out == nil {
		return nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func argStr(args []any, i int) string {
	if i < len(args) {
		s, _ := args[i].(string)
		return s
	}
	return ""
}

func argNum(args []any, i int) float64 {
	if i < len(args) {
		switch v := args[i].(type) {
		case int:
			return float64(v)
		case float64:
			return v
		}
	}
	return 0
}

func argStrings(args []any, i int) []string {
	if i < len(args) {
		s, _ := args[i].([]string)
		return s
	}
	return nil
}

func (m *musicApp) Call(out any, fn string, args ...any) error {
	switch fn {
	case "state":
		st, err := m.state()
		if err != nil {
			return err
		}
		return fill(out, st)
	case "lib":
		body := map[string]string{"recent": jsRecent, "playlists": jsPlaylists, "albums": jsAlbums, "songs": jsSongs}[argStr(args, 0)]
		if body == "" {
			return fmt.Errorf("unknown library section %q", argStr(args, 0))
		}
		return m.items(out, body, nil)
	case "queue":
		return m.items(out, jsQueue, nil)
	case "tracks":
		return m.tracks(out, argStr(args, 0), argStr(args, 1))
	case "search":
		return m.search(out, argStr(args, 0))
	case "playContainer":
		return m.playContainer(argStr(args, 0), argStr(args, 1), int(argNum(args, 2)))
	case "playSongs":
		return m.playSongs(argStrings(args, 0), int(argNum(args, 1)))
	case "jump":
		return m.jxa(jsJump, map[string]int{"i": int(argNum(args, 0))}, nil)
	case "toggle":
		return m.jxa(jsToggle, nil, nil)
	case "next":
		return m.jxa(jsNext, nil, nil)
	case "prev":
		return m.jxa(jsPrev, nil, nil)
	case "seek":
		return m.jxa(jsSeek, map[string]float64{"d": argNum(args, 0)}, nil)
	case "vol":
		return m.jxa(jsVol, map[string]float64{"d": argNum(args, 0)}, nil)
	case "shuffle":
		return m.jxa(jsShuffle, nil, nil)
	case "repeat":
		st, err := m.state()
		if err != nil {
			return err
		}
		return m.jxa(jsRepeat, map[string]string{"mode": []string{"off", "one", "all"}[(st.Repeat+1)%3]}, nil)
	case "stop":
		return m.jxa(jsStop, nil, nil)
	}
	return fmt.Errorf("unsupported action %q", fn)
}

// items runs a script that returns a list of items.
func (m *musicApp) items(out any, body string, args any) error {
	var items []Item
	if err := m.jxa(body, args, &items); err != nil {
		return err
	}
	if items == nil {
		items = []Item{}
	}
	return fill(out, items)
}

func (m *musicApp) rememberCatalog(it Item, page string) {
	m.mu.Lock()
	m.catalog[it.ID] = page
	m.mu.Unlock()
}

func (m *musicApp) tracks(out any, typ, id string) error {
	switch {
	case strings.HasPrefix(id, catalogTag):
		res, err := itunesGet(m.itunes, "/lookup", url.Values{"id": {strings.TrimPrefix(id, catalogTag)}, "entity": {"song"}})
		if err != nil {
			return err
		}
		items := []Item{}
		for _, r := range res {
			if it, page, ok := itunesItem(r); ok && it.Type == "songs" {
				m.rememberCatalog(it, page)
				items = append(items, it)
			}
		}
		return fill(out, items)
	case typ == "library-playlists":
		return m.items(out, jsPlaylistTracks, map[string]string{"id": id})
	case typ == "library-albums":
		return m.items(out, jsAlbumTracks, map[string]string{"id": id})
	}
	return fmt.Errorf("cannot list the tracks of a %s", typ)
}

// search looks in the library first, then in Apple's catalog. A catalog
// failure (offline, say) only drops those rows.
func (m *musicApp) search(out any, term string) error {
	var lib struct {
		Albums []Item `json:"albums"`
		Songs  []Item `json:"songs"`
	}
	libErr := m.jxa(jsSearch, map[string]string{"q": term}, &lib)
	items := append(append([]Item{}, lib.Albums...), lib.Songs...)

	var catalogErr error
	for _, entity := range []string{"song", "album"} {
		limit := "25"
		if entity == "album" {
			limit = "10"
		}
		res, err := itunesGet(m.itunes, "/search", url.Values{"term": {term}, "media": {"music"}, "entity": {entity}, "limit": {limit}})
		if err != nil {
			catalogErr = err
			continue
		}
		for _, r := range res {
			if it, page, ok := itunesItem(r); ok {
				m.rememberCatalog(it, page)
				if it.Type == "songs" && it.Album != "" {
					it.Album += " [Apple Music]"
				}
				items = append(items, it)
			}
		}
	}
	if len(items) == 0 {
		if libErr != nil {
			return libErr
		}
		if catalogErr != nil {
			return catalogErr
		}
	}
	if items == nil {
		items = []Item{}
	}
	return fill(out, items)
}

func (m *musicApp) openCatalog(id string) error {
	m.mu.Lock()
	page := m.catalog[id]
	m.mu.Unlock()
	if page == "" {
		return errors.New("that result is no longer known; search again")
	}
	if err := m.open(musicURL(page)); err != nil {
		return err
	}
	return notice("Opened in Music. Songs from Apple's catalog cannot be queued from here; press play in Music if it did not start")
}

func (m *musicApp) playContainer(typ, id string, start int) error {
	switch {
	case strings.HasPrefix(id, catalogTag):
		return m.openCatalog(id)
	case typ == "library-playlists":
		return m.jxa(jsPlayPlaylist, map[string]any{"id": id, "start": start}, nil)
	case typ == "library-albums":
		return m.jxa(jsPlayAlbum, map[string]any{"id": id, "start": start, "max": maxQueue, "name": queueName}, nil)
	}
	return fmt.Errorf("cannot play a %s", typ)
}

func (m *musicApp) playSongs(ids []string, start int) error {
	if len(ids) == 0 {
		return nil
	}
	if start < 0 || start >= len(ids) {
		start = 0
	}
	if strings.HasPrefix(ids[start], catalogTag) {
		return m.openCatalog(ids[start])
	}
	var lib []string
	for _, id := range ids[start:] {
		if !strings.HasPrefix(id, catalogTag) {
			lib = append(lib, id)
		}
	}
	if len(lib) > maxQueue {
		lib = lib[:maxQueue]
	}
	return m.jxa(jsPlaySongs, map[string]any{"ids": lib, "name": queueName}, nil)
}
