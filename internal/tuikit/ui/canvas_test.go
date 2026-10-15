package ui

import (
	"strings"
	"testing"
)

func TestCanvasTextAndRender(t *testing.T) {
	cv := NewCanvas(10, 2)
	if n := cv.Text(0, 0, "Hello world", Style{Bold: true}, 8); n != 8 {
		t.Fatalf("cut to 8, got %d", n)
	}
	cv.Text(0, 1, "日本", Style{}, 10) // wide characters take two cells
	if got := cv.Plain(); got != "Hello w…  \n日本      " {
		t.Fatalf("plain:\n%q", got)
	}
	out := cv.Render(ColorsTrue)
	if !strings.Contains(out, "\x1b[0;1m") || !strings.Contains(out, "\x1b[0m") {
		t.Fatalf("styles: %q", out)
	}
	if cv.At(9, 1).R != ' ' {
		t.Fatal("At")
	}
}

func TestColours(t *testing.T) {
	if Mix("#000000", "#FFFFFF", 0.5) != "#808080" || ReadableOn("#FFFF00") != "#000000" || ReadableOn("#202020") != "#FFFFFF" {
		t.Fatal("mix or readable")
	}
	if r, g, b, ok := RGB("#FF2D55FF"); !ok || r != 255 || g != 45 || b != 85 {
		t.Fatal("RGB with alpha")
	}
	if nearest256(255, 0, 0) != 196 {
		t.Fatalf("nearest256 red: %d", nearest256(255, 0, 0))
	}
}

func TestWrap(t *testing.T) {
	got := Wrap("one two three four", 9)
	if strings.Join(got, "|") != "one two|three|four" {
		t.Fatalf("%q", got)
	}
}
