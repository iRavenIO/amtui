package main

import (
	"os"
	"testing"
)

// Resolves lyrics through the running engine; run with ENGINE_LIVE=1.
func TestFetchLyricsLive(t *testing.T) {
	if os.Getenv("ENGINE_LIVE") == "" {
		t.Skip("set ENGINE_LIVE=1")
	}
	b, err := connect()
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, it := range []Item{
		{ID: "x1", Cid: "90034188", Name: "Island - Jazireh", Artist: "Siavash Ghomayshi", Dur: 225},
		{ID: "x2", Cid: "1488408568", Name: "Blinding Lights", Artist: "The Weeknd", Dur: 200},
	} {
		lines, src := fetchLyrics(b, it)
		if len(lines) == 0 {
			t.Fatalf("%s: no lyrics", it.Name)
		}
		t.Logf("%s: %d lines from %s; line 1 at %.1fs %q, last at %.1fs", it.Name, len(lines), src, lines[0].At, lines[0].Text, lines[len(lines)-1].At)
	}
}
