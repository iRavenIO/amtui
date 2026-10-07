package main

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestSixelOverlay(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 4), 128, 255})
		}
	}
	data := encodeSixel(img, 60, 60)
	if !strings.HasPrefix(data, "\x1bP") || !strings.HasSuffix(data, "\x1b\\") || strings.Contains(data, "\n") {
		t.Fatalf("unexpected sixel framing: %q...", data[:min(20, len(data))])
	}
	frame := "aaaa\nbbbb\ncccc\ndddd"
	out := overlaySixel(frame, 1, 1, 2, data)
	lines := strings.Split(out, "\n")
	if len(lines) != 4 || lines[0] != "aaaa" || lines[1] != "bbbb" || lines[3] != "dddd" {
		t.Fatalf("overlay disturbed other lines: %q", lines)
	}
	if !strings.HasPrefix(lines[2], "cccc\x1b7\x1b[2;2H\x1bP") || !strings.HasSuffix(lines[2], "\x1b8") {
		t.Fatalf("overlay not attached to the last art line: %q", lines[2][:30])
	}
	// The renderer must see the line as plain width 4, or it would truncate it.
	if w := ansi.StringWidth(lines[2]); w != 4 {
		t.Fatalf("overlay line width = %d, want 4", w)
	}
	// A change in any covered line must change the line that carries the image.
	out2 := overlaySixel("aaaa\nbXbb\ncccc\ndddd", 1, 1, 2, data)
	if strings.Split(out2, "\n")[2] == lines[2] {
		t.Fatal("marker did not change when a covered line changed")
	}
}

func TestFFTBandsFollowPitch(t *testing.T) {
	peakBand := func(freq float64) int {
		buf := make([]complex128, fftSize)
		for i := range buf {
			buf[i] = complex(math.Sin(2*math.Pi*freq*float64(i)/sampleRate), 0)
		}
		fft(buf)
		edges := bandEdges()
		best, bestV := 0, 0.0
		for b := 0; b < numBands; b++ {
			v := 0.0
			for k := edges[b]; k < edges[b+1]; k++ {
				v += real(buf[k])*real(buf[k]) + imag(buf[k])*imag(buf[k])
			}
			if v > bestV {
				best, bestV = b, v
			}
		}
		return best
	}
	lo, mid, hi := peakBand(100), peakBand(1000), peakBand(8000)
	if !(lo < mid && mid < hi) {
		t.Fatalf("bands not ordered by pitch: 100Hz->%d 1kHz->%d 8kHz->%d", lo, mid, hi)
	}
}
