package main

import (
	"image/color"
	"strings"
	"testing"
)

func TestBigLyricSixelTransparent(t *testing.T) {
	if loadBigRenderer() == nil {
		t.Skip("no fonts")
	}
	img, _, _ := bigLyricImage("sing along", 4, 100, 20, 10, 21, color.RGBA{250, 180, 200, 255}, color.RGBA{30, 30, 46, 255})
	if img == nil {
		t.Fatal("no image")
	}
	clear, solid := 0, 0
	for i := 3; i < len(img.Pix); i += 4 {
		switch img.Pix[i] {
		case 0:
			clear++
		case 255:
			solid++
		default:
			t.Fatalf("pixel with partial alpha %d", img.Pix[i])
		}
	}
	if clear == 0 || solid == 0 {
		t.Fatalf("clear=%d solid=%d", clear, solid)
	}
	if s := encodeSixelImage(img); !strings.HasPrefix(s, "\x1bP0;1;8q") {
		t.Fatalf("not a transparent Sixel: %q", s[:12])
	}
}
