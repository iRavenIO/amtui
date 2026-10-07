package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"strconv"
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

func TestParseDA1(t *testing.T) {
	cases := []struct {
		in          string
		sixel, done bool
	}{
		{"\x1b[?62;4;22c", true, true},
		{"\x1b[?62;22c", false, true},
		{"\x1b[?62;4", false, false},
		{"junk\x1b[?65;1;4;6c", true, true},
	}
	for _, c := range cases {
		s, d := parseDA1([]byte(c.in))
		if s != c.sixel || d != c.done {
			t.Errorf("parseDA1(%q) = %v,%v want %v,%v", c.in, s, d, c.sixel, c.done)
		}
	}
}

func TestBigLyricImage(t *testing.T) {
	if loadBigRenderer() == nil {
		t.Skip("no fonts")
	}
	fg, bg := color.RGBA{250, 180, 200, 255}, color.RGBA{30, 30, 46, 255}
	for _, text := range []string{"Hello world, sing along", "عطر کوچه باغ نمناک، با تو بوی خاک و بارون"} {
		img, cols, rows := bigLyricImage(text, 6, 150, 30, 10, 21, fg, bg)
		if img == nil {
			t.Fatalf("%q: no image", text)
		}
		b := img.Bounds()
		if cols > 150 || b.Dx() != cols*10 || b.Dy()%6 != 0 || b.Dy() > rows*21 || rows%6 != 0 {
			t.Fatalf("%q: %dx%d px for %d cols x %d rows", text, b.Dx(), b.Dy(), cols, rows)
		}
		if os.Getenv("SAVE") != "" {
			f, _ := os.Create(os.Getenv("SAVE") + "/" + strconv.Itoa(len(text)) + ".png")
			png.Encode(f, img)
			f.Close()
		}
	}
}
