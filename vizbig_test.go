package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestVizBigSixelPlacement(t *testing.T) {
	if loadBigRenderer() == nil {
		t.Skip("no fonts")
	}
	m := newModel()
	m.w, m.h, m.viz, m.ready = 140, 48, true, true
	m.sixelOK, m.cellW, m.cellH = true, 10, 21
	m.lyrSize = 3
	m.st = State{St: stPlaying, T: 5, Dur: 200, Np: &Item{ID: "1", Name: "Song", Artist: "Artist"}}
	m.lyrics = []LyricLine{{At: 0, Text: "first line"}, {At: 4, Text: "the line we sing now"}, {At: 9, Text: "next line"}}

	frame := m.vizView()
	lines := strings.Split(frame, "\n")
	if len(lines) != m.h {
		t.Fatalf("frame has %d lines, want %d", len(lines), m.h)
	}
	at := -1
	for i, l := range lines {
		if strings.Contains(l, "\x1bP") {
			at = i
		}
	}
	if at < 0 {
		t.Fatal("no Sixel picture in the frame")
	}
	big := m.bigLyrics(m.w, m.h-3-2-4-4)
	first := at - len(big.lines) + 1
	if !strings.Contains(lines[first-2], "first line") || !strings.Contains(lines[at+2], "next line") {
		t.Fatalf("picture not between the neighbouring lines:\n%q\n%q", lines[first-2], lines[at+2])
	}
	for i := first; i <= at; i++ {
		if strings.TrimSpace(strings.SplitN(lines[i], "\x1b", 2)[0]) != "" {
			t.Fatalf("line %d under the picture is not blank: %q", i, lines[i])
		}
	}
	if !strings.Contains(lines[at], "\x1b["+itoa(first+1)+";") {
		t.Fatalf("picture not positioned at row %d", first+1)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
