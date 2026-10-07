package main

import (
	"os"
	"testing"
)

func TestParseTTMLUnsyncedKeepsVerses(t *testing.T) {
	ttml := `<tt itunes:timing="None"><head><iTunesMetadata leadingSilence="0.300"/></head><body>` +
		`<div><p>one</p><p>two</p></div><div><p>three</p></div></body></tt>`
	lines, synced, silence := parseTTML(ttml)
	if synced || len(lines) != 3 || silence != 0.3 {
		t.Fatalf("got synced=%v n=%d silence=%v", synced, len(lines), silence)
	}
	if lines[0].Stanza || lines[1].Stanza || !lines[2].Stanza {
		t.Fatalf("verse starts wrong: %+v", lines)
	}
}

func TestParseTTMLSynced(t *testing.T) {
	ttml := `<tt><body><div><p begin="1.5" end="3">a</p><p begin="1:02.25">b <span>c</span></p></div></body></tt>`
	lines, synced, _ := parseTTML(ttml)
	if !synced || len(lines) != 2 || lines[1].At != 62.25 || lines[1].Text != "b c" {
		t.Fatalf("got %v %+v", synced, lines)
	}
}

func TestParseLRC(t *testing.T) {
	lines := parseLRC("[ar:x]\n[00:12.50] hello\n[01:00.00][00:05.00] chorus\n")
	if len(lines) != 3 || lines[0].At != 5 || lines[1].Text != "hello" || lines[2].At != 60 {
		t.Fatalf("got %+v", lines)
	}
}

func TestEstimateTiming(t *testing.T) {
	in := []LyricLine{{Text: "a"}, {Text: "bb"}, {Text: "ccc", Stanza: true}, {Text: "d"}}
	out := estimateTiming(in, 200, 0.3)
	if out[0].At < 15 || out[len(out)-1].At > 184 {
		t.Fatalf("outside the sung part: %+v", out)
	}
	for i := 1; i < len(out); i++ {
		if out[i].At <= out[i-1].At {
			t.Fatalf("not increasing: %+v", out)
		}
	}
	// the verse break leaves a bigger gap before the new verse
	if out[2].At-out[1].At <= out[1].At-out[0].At {
		t.Fatalf("no verse gap: %+v", out)
	}
}

func TestWordOverlap(t *testing.T) {
	ref := []LyricLine{{Text: "تنها ترین خاک خدا"}, {Text: "من تشنه‌ی محبتم"}}
	if o := wordOverlap(ref, "تنها ترين خاك خدا من تشنه ی محبتم"); o < 0.8 {
		t.Fatalf("same words scored %.2f", o)
	}
	if o := wordOverlap(ref, "من همون جزیره بودم خاکی و صمیمی و گرم"); o >= 0.5 {
		t.Fatalf("different song scored %.2f", o)
	}
}

func TestTitleVariants(t *testing.T) {
	v := titleVariants("Island - Jazireh (Live)")
	want := map[string]bool{"Island - Jazireh (Live)": true, "Island - Jazireh": true, "Island": true, "Jazireh": true}
	for _, s := range v {
		delete(want, s)
	}
	if len(want) != 0 {
		t.Fatalf("missing %v in %v", want, v)
	}
	if mainArtist("Masih & Arash AP") != "Masih" {
		t.Fatal("mainArtist")
	}
}

// Live lookup against lrclib.net; run with LRCLIB_LIVE=1.
func TestLRCLIBLive(t *testing.T) {
	if os.Getenv("LRCLIB_LIVE") == "" {
		t.Skip("set LRCLIB_LIVE=1")
	}
	// Without reference words: the duration match is taken.
	tr, ok := lrclibFind(Item{Name: "Blinding Lights", Artist: "The Weeknd", Dur: 200}, nil)
	if !ok || tr.SyncedLyrics == "" {
		t.Fatalf("no synced match: %+v", tr)
	}
	lines := parseLRC(tr.SyncedLyrics)
	t.Logf("matched %q by %q (%.1fs), %d lines", tr.TrackName, tr.ArtistName, tr.Duration, len(lines))

	// With Apple's words: every LRCLIB "Island - Jazireh" carries another
	// song's lyrics, so none may be accepted.
	apple := []LyricLine{{Text: "منم"}, {Text: "روی زمین"}, {Text: "تنها ترین خاک خدا"}, {Text: "همه تنم در حسرت یه جای پاک"},
		{Text: "جزیره ام، جزیره ای که همیشه تو غربتم"}, {Text: "تنهام نزار ای رهگذر"}, {Text: "من تشنه ی محبتم"}}
	if tr, ok := lrclibFind(Item{Name: "Island - Jazireh", Artist: "Siavash Ghomayshi", Dur: 225}, apple); ok {
		t.Fatalf("accepted the wrong song's lyrics: %q %.0fs", tr.TrackName, tr.Duration)
	}
}
