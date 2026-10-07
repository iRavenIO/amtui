package main

import (
	"encoding/json"
	"html"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Lyrics come from, in order of preference:
//   1. Apple Music, when its TTML is time-synced;
//   2. LRCLIB (lrclib.net, a free public lyrics database), matched on
//      artist, title and duration, when it has a synced version;
//   3. Apple's (or LRCLIB's) plain text, spread over the song by an estimate,
//      so it still scrolls.
// Only the song's title, artist, album and duration are sent to LRCLIB.

type LyricLine struct {
	At     float64 // seconds; -1 when not time-synced
	Text   string
	Stanza bool // first line of a new verse
}

const (
	srcApple     = "Apple Music"
	srcLRCLIB    = "LRCLIB"
	srcEstimated = "estimated timing"
)

var (
	reDiv     = regexp.MustCompile(`(?s)<div\b[^>]*>(.*?)</div>`)
	reP       = regexp.MustCompile(`(?s)<p\b([^>]*)>(.*?)</p>`)
	reBeg     = regexp.MustCompile(`begin="([^"]+)"`)
	reTags    = regexp.MustCompile(`<[^>]+>`)
	reSilence = regexp.MustCompile(`leadingSilence="([0-9.]+)"`)
	reLRCTime = regexp.MustCompile(`\[(\d+):(\d+(?:\.\d+)?)\]`)
)

// parseTTML returns the lines, whether they are time-synced, and Apple's
// leading-silence hint (seconds).
func parseTTML(ttml string) ([]LyricLine, bool, float64) {
	var out []LyricLine
	synced := true
	divs := reDiv.FindAllStringSubmatch(ttml, -1)
	if divs == nil {
		divs = [][]string{{ttml, ttml}}
	}
	for _, d := range divs {
		first := true
		for _, m := range reP.FindAllStringSubmatch(d[1], -1) {
			at := -1.0
			if b := reBeg.FindStringSubmatch(m[1]); b != nil {
				at = parseClock(b[1])
			} else {
				synced = false
			}
			text := strings.TrimSpace(html.UnescapeString(reTags.ReplaceAllString(m[2], "")))
			out = append(out, LyricLine{At: at, Text: text, Stanza: first && len(out) > 0})
			first = false
		}
	}
	silence := 0.0
	if s := reSilence.FindStringSubmatch(ttml); s != nil {
		silence, _ = strconv.ParseFloat(s[1], 64)
	}
	return out, synced && len(out) > 0, silence
}

func parseClock(s string) float64 {
	s = strings.TrimSuffix(s, "s")
	total := 0.0
	for _, p := range strings.Split(s, ":") {
		v, _ := strconv.ParseFloat(p, 64)
		total = total*60 + v
	}
	return total
}

// parseLRC reads "[mm:ss.xx] text" lines (several stamps per line allowed).
func parseLRC(lrc string) []LyricLine {
	var out []LyricLine
	for _, raw := range strings.Split(lrc, "\n") {
		stamps := reLRCTime.FindAllStringSubmatch(raw, -1)
		if stamps == nil {
			continue
		}
		text := strings.TrimSpace(reLRCTime.ReplaceAllString(raw, ""))
		for _, s := range stamps {
			mm, _ := strconv.ParseFloat(s[1], 64)
			ss, _ := strconv.ParseFloat(s[2], 64)
			out = append(out, LyricLine{At: mm*60 + ss, Text: text})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// plainLyrics splits unsynced text into lines; blank lines mark new verses.
func plainLyrics(text string) []LyricLine {
	var out []LyricLine
	gap := false
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			gap = len(out) > 0
			continue
		}
		out = append(out, LyricLine{Text: line, Stanza: gap})
		gap = false
	}
	return out
}

// estimateTiming spreads unsynced lines over the song: longer lines and verse
// breaks take more time, and the intro and outro are left instrumental.
func estimateTiming(lines []LyricLine, dur, silence float64) []LyricLine {
	if len(lines) == 0 || dur <= 0 {
		return lines
	}
	start := math.Max(silence, dur*0.08)
	end := dur * 0.92
	weights := make([]float64, len(lines))
	total := 0.0
	for i, l := range lines {
		wt := 2 + float64(utf8.RuneCountInString(l.Text))/5
		if l.Stanza {
			wt += 5
		}
		weights[i] = wt
		total += wt
	}
	out := make([]LyricLine, len(lines))
	acc := 0.0
	for i, l := range lines {
		if l.Stanza {
			acc += 5 // the gap belongs before the new verse
		}
		l.At = start + (end-start)*acc/total
		out[i] = l
		acc += weights[i]
		if l.Stanza {
			acc -= 5
		}
	}
	return out
}

// ---------- LRCLIB ----------

type lrclibTrack struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
}

var lrcClient = &http.Client{Timeout: 6 * time.Second}

func lrclibGet(path string, q url.Values) ([]byte, bool) {
	req, _ := http.NewRequest("GET", "https://lrclib.net/api/"+path+"?"+q.Encode(), nil)
	req.Header.Set("User-Agent", "amtui/0.1 (terminal Apple Music player)")
	resp, err := lrcClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, false
	}
	var buf strings.Builder
	b := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(b)
		buf.Write(b[:n])
		if err != nil {
			break
		}
	}
	return []byte(buf.String()), true
}

var reParen = regexp.MustCompile(`\s*[(\[][^)\]]*[)\]]`)

// titleVariants: Apple titles like "Island - Jazireh" or "Song (feat. X)"
// are often stored differently in LRCLIB.
func titleVariants(name string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[strings.ToLower(s)] {
			seen[strings.ToLower(s)] = true
			out = append(out, s)
		}
	}
	add(name)
	clean := reParen.ReplaceAllString(name, "")
	add(clean)
	for _, part := range strings.Split(clean, " - ") {
		add(part)
	}
	for _, part := range strings.Split(clean, "/") {
		add(part)
	}
	return out
}

func mainArtist(a string) string {
	for _, sep := range []string{" & ", ", ", " feat. ", " ft. ", " x "} {
		if i := strings.Index(a, sep); i > 0 {
			a = a[:i]
		}
	}
	return strings.TrimSpace(a)
}

// lrclibFind returns the best LRCLIB match within 3 s of the song's length.
// When Apple gave us the words (ref), a candidate must contain the same
// words: LRCLIB entries are user-submitted and sometimes carry the lyrics of
// another song with the same title.
func lrclibFind(it Item, ref []LyricLine) (*lrclibTrack, bool) {
	dur := float64(it.Dur)
	var best *lrclibTrack
	bestScore := math.Inf(1)
	consider := func(t lrclibTrack) {
		d := math.Abs(t.Duration - dur)
		if dur > 0 && d > 3 {
			return
		}
		if len(ref) > 0 {
			text := t.PlainLyrics
			if t.SyncedLyrics != "" {
				text = ""
				for _, l := range parseLRC(t.SyncedLyrics) {
					text += l.Text + " "
				}
			}
			if wordOverlap(ref, text) < 0.5 {
				return
			}
		}
		score := d
		if t.SyncedLyrics == "" {
			score += 100 // plain text only as a last resort
		}
		if score < bestScore {
			bestScore, best = score, &t
		}
	}
	artist := mainArtist(it.Artist)
	for _, title := range titleVariants(it.Name) {
		q := url.Values{"track_name": {title}, "artist_name": {artist}}
		if data, ok := lrclibGet("search", q); ok {
			var res []lrclibTrack
			if json.Unmarshal(data, &res) == nil {
				for _, t := range res {
					consider(t)
				}
			}
		}
		if best != nil && best.SyncedLyrics != "" {
			break
		}
	}
	return best, best != nil
}

// fetchLyrics resolves the best available lyrics for the playing song.
func fetchLyrics(b Player, it Item) ([]LyricLine, string) {
	var apple []LyricLine
	var synced bool
	var silence float64
	if ls, ok := b.(lyricsSource); ok {
		// The Music app has the words as plain text (no timing).
		apple = plainLyrics(ls.TrackLyrics(it))
	} else {
		var ttml string
		if it.Cid != "" {
			b.Call(&ttml, "lyrics", it.Cid)
		}
		apple, synced, silence = parseTTML(ttml)
	}
	if synced {
		return apple, srcApple
	}
	if t, ok := lrclibFind(it, apple); ok {
		if t.SyncedLyrics != "" {
			if l := parseLRC(t.SyncedLyrics); len(l) > 0 {
				return l, srcLRCLIB
			}
		}
		if len(apple) == 0 && t.PlainLyrics != "" {
			for i, line := range strings.Split(t.PlainLyrics, "\n") {
				apple = append(apple, LyricLine{Text: strings.TrimSpace(line), Stanza: i > 0 && line == ""})
			}
		}
	}
	if len(apple) > 0 {
		return estimateTiming(apple, float64(it.Dur), silence), srcEstimated
	}
	return []LyricLine{}, ""
}

// normWords splits text into comparable words: Arabic/Persian letter
// variants unified, ZWNJ and punctuation removed, lower-cased.
func normWords(text string) map[string]bool {
	r := strings.NewReplacer("ي", "ی", "ك", "ک", "ى", "ی", "ة", "ه", "\u200c", "", "أ", "ا", "إ", "ا", "آ", "ا")
	text = strings.ToLower(r.Replace(text))
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(text, func(c rune) bool {
		return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c > 0x7f && !strings.ContainsRune("،؛؟«»…—–", c))
	}) {
		if len([]rune(w)) > 1 {
			words[w] = true
		}
	}
	return words
}

// wordOverlap is the share of the smaller vocabulary found in the other.
func wordOverlap(ref []LyricLine, text string) float64 {
	all := ""
	for _, l := range ref {
		all += l.Text + " "
	}
	a, b := normWords(all), normWords(text)
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	common := 0
	for w := range a {
		if b[w] {
			common++
		}
	}
	return float64(common) / math.Min(float64(len(a)), float64(len(b)))
}
