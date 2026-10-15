package main

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

var fitSizes = func() [][2]int {
	var s [][2]int
	for _, w := range []int{40, 60, 64, 66, 70, 80, 100, 117, 118, 130, 140, 200} {
		for _, h := range []int{7, 8, 9, 10, 13, 16, 20, 24, 30, 45} {
			s = append(s, [2]int{w, h})
		}
	}
	return s
}()

// A frame taller than the terminal scrolls the alternate screen, which
// looks like the app is bigger than its window: the top of the UI is pushed
// out of view. Every view must fit both ways.
func checkFits(t *testing.T, name string, m model, frame string) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) > m.h {
		t.Errorf("%s %dx%d sixel=%v: frame has %d lines, window has %d rows", name, m.w, m.h, m.sixelOK, len(lines), m.h)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > m.w {
			t.Errorf("%s %dx%d sixel=%v: line %d is %d cols wide, window is %d", name, m.w, m.h, m.sixelOK, i, w, m.w)
			break
		}
	}
}

func fitModel(sixel bool, w, h int) model {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 4), 128, 255})
		}
	}
	m := newModel()
	m.w, m.h, m.ready, m.stAt = w, h, true, time.Now()
	m.cellW, m.cellH, m.sixelOK = 9, 19, sixel
	m.artImg, m.artURL, m.artTint = img, "art", m.th.Magenta
	m.st = State{St: stPlaying, T: 5, Dur: 200, Vol: 0.5, Shuffle: 1, Repeat: 1, Pos: 3, Len: 27,
		Np: &Item{ID: "1", Name: "A Rather Long Song Name", Artist: "The Artist", Album: "The Album", Dur: 200}}
	items := make([]Item, 30)
	for i := range items {
		items[i] = Item{ID: fmt.Sprintf("%d", i), Name: fmt.Sprintf("Song number %d with a longish name", i+1),
			Artist: "An Artist Name", Album: "An Album Name", Dur: 100 + i}
	}
	m.stack = []*view{{title: "Recently Played", items: items}}
	return m
}

func TestViewFitsWindow(t *testing.T) {
	for _, sixel := range []bool{false, true} {
		for _, sz := range fitSizes {
			m := fitModel(sixel, sz[0], sz[1])
			checkFits(t, "library", m, m.View())
			checkFits(t, "help", m, m.helpView())
		}
	}
}

func TestVizViewFitsWindow(t *testing.T) {
	for _, sz := range fitSizes {
		m := fitModel(true, sz[0], sz[1])
		m.viz = true
		m.lyrics = []LyricLine{{At: 0, Text: "first line"}, {At: 4, Text: "the line we sing now, which is fairly long"}, {At: 9, Text: "next line"}}
		m.lyrSize = 0
		checkFits(t, "viz", m, m.vizView())
		if loadBigRenderer() == nil {
			continue // big lyrics need the fonts
		}
		m.lyrSize = 3
		checkFits(t, "viz-big", m, m.vizView())
	}
}
