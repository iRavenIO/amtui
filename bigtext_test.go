package main

import (
	"image"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestQuadrants(t *testing.T) {
	// 2x2 cells of 2x4-pixel dots: light the top-left and bottom-right dots of cell 0.
	img := image.NewAlpha(image.Rect(0, 0, 8, 16))
	fill := func(x0, y0 int) {
		for y := y0; y < y0+4; y++ {
			for x := x0; x < x0+2; x++ {
				img.Pix[y*img.Stride+x] = 255
			}
		}
	}
	fill(0, 0)
	fill(2, 4)
	got := quadrants(img, 0, 16, 2, 2)
	if len(got) != 2 || got[0] != "▚ " || got[1] != "  " {
		t.Fatalf("quadrants = %q", got)
	}
}

func TestBigLyric(t *testing.T) {
	if loadBigRenderer() == nil {
		t.Skip("no fonts")
	}
	for _, text := range []string{"Hello world, sing along", "عطر کوچه باغ نمناک"} {
		lines := bigLyric(text, 6, 120, 30)
		if len(lines) != 6 {
			t.Fatalf("%q: %d lines", text, len(lines))
		}
		for _, l := range lines {
			if utf8.RuneCountInString(l) > 120 {
				t.Fatalf("%q: line wider than 120 cols", text)
			}
		}
		if !strings.ContainsAny(strings.Join(lines, ""), "█▀▄▌▐") {
			t.Fatalf("%q: nothing drawn", text)
		}
		if os.Getenv("SHOW") != "" {
			t.Log("\n" + strings.Join(lines, "\n"))
		}
	}
	// Too narrow for the size asked: it wraps, then shrinks, but always fits.
	lines := bigLyric("a long line that has to wrap onto more rows", 8, 40, 30)
	if len(lines) == 0 || len(lines) > 30 {
		t.Fatalf("wrap: %d lines", len(lines))
	}
	for _, l := range lines {
		if utf8.RuneCountInString(l) > 40 {
			t.Fatal("wrap: line wider than 40 cols")
		}
	}
}
