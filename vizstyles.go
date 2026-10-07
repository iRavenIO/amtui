package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/lucasb-eyer/go-colorful"
)

// Visualizer styles. Each draws exactly h lines of width w from the smoothed
// spectrum (m.bars / m.peaks) or the raw waveform (m.an.Wave()).

type vizStyle struct {
	key, name string
	draw      func(m model, w, h int) string
}

var vizStyles = []vizStyle{
	{"mirror", "Mirror", drawMirror},
	{"bars", "Bars", drawBars},
	{"led", "LED", drawLED},
	{"wave", "Wave", drawWave},
	{"orbit", "Orbit", drawOrbit},
	{"mountain", "Mountain", drawMountain},
}

func vizStyleFile() string { return filepath.Join(dataDir(), "viz-style") }

func loadVizStyle() int {
	data, err := os.ReadFile(vizStyleFile())
	if err != nil {
		return 0
	}
	key := strings.TrimSpace(string(data))
	for i, s := range vizStyles {
		if s.key == key {
			return i
		}
	}
	return 0
}

func saveVizStyle(i int) {
	os.MkdirAll(dataDir(), 0o755)
	os.WriteFile(vizStyleFile(), []byte(vizStyles[i].key+"\n"), 0o644)
}

// ---------- shared helpers ----------

type palette struct{ accent, tint, bg, fg colorful.Color }

func (m model) pal() palette {
	var p palette
	p.accent, _ = colorful.Hex(m.th.Accent)
	p.tint, _ = colorful.Hex(m.artTint)
	p.bg, _ = colorful.Hex(m.th.Bg)
	p.fg, _ = colorful.Hex(m.th.Fg)
	return p
}

// sample reads the spectrum at position x in [0,1], interpolating between
// bands and leaving out the very top, which is mostly air.
func (m model) sample(x float64) (level, peak float64) {
	pos := x * float64(numBands*85/100-1)
	i := int(pos)
	if i < 0 {
		i = 0
	}
	if i >= numBands-1 {
		return m.bars[numBands-1], m.peaks[numBands-1]
	}
	f := pos - float64(i)
	f = (1 - math.Cos(f*math.Pi)) / 2 // smooth between bands
	return m.bars[i]*(1-f) + m.bars[i+1]*f, math.Max(m.peaks[i], m.peaks[i+1])
}

func (m model) bass() float64 {
	s := 0.0
	for i := 0; i < 8; i++ {
		s += m.bars[i]
	}
	return s / 8
}

const eighthBlocks = " ▁▂▃▄▅▆▇█"

// blockCell returns the block for a cell fromBottom rows above the base of a
// bar that is height*h rows tall (eighth-cell resolution).
func blockCell(height float64, h, fromBottom int) string {
	lv := int(height*float64(h*8)) - fromBottom*8
	switch {
	case lv >= 8:
		return "█"
	case lv > 0:
		return string([]rune(eighthBlocks)[lv])
	}
	return " "
}

func padLines(lines []string, h int) string {
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines[:h], "\n")
}

// ---------- braille canvas ----------

// canvas is a 2x4-dots-per-cell braille drawing surface.
type canvas struct {
	w, h int // in cells
	bits []uint8
}

func newCanvas(w, h int) *canvas { return &canvas{w: w, h: h, bits: make([]uint8, w*h)} }

var brailleBit = [4][2]uint8{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

func (c *canvas) set(x, y int) {
	if x < 0 || y < 0 || x >= c.w*2 || y >= c.h*4 {
		return
	}
	c.bits[(y/4)*c.w+x/2] |= brailleBit[y%4][x%2]
}

func (c *canvas) line(x0, y0, x1, y1 int) {
	dx, dy := abs(float64(x1-x0)), -abs(float64(y1-y0))
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	err := dx + dy
	for {
		c.set(x0, y0)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

// render colours each non-empty cell with color(cx, cy).
func (c *canvas) render(color func(cx, cy int) colorful.Color) string {
	lines := make([]string, c.h)
	for cy := 0; cy < c.h; cy++ {
		var sb strings.Builder
		last := ""
		for cx := 0; cx < c.w; cx++ {
			b := c.bits[cy*c.w+cx]
			if b == 0 {
				sb.WriteByte(' ')
				continue
			}
			seq := rgbSeq(color(cx, cy))
			if seq != last {
				sb.WriteString(seq)
				last = seq
			}
			sb.WriteRune(rune(0x2800 + int(b)))
		}
		sb.WriteString("\x1b[0m")
		lines[cy] = sb.String()
	}
	return strings.Join(lines, "\n")
}

// ---------- 1. Mirror: bars around the centre, bass in the middle ----------

func drawMirror(m model, w, h int) string {
	p := m.pal()
	specH := h * 3 / 4
	reflH := h - specH
	barW, gap := 2, 1
	nb := (w - 4) / (barW + gap)
	if nb%2 == 1 {
		nb--
	}
	half := nb / 2
	heights, peaks := make([]float64, nb), make([]float64, nb)
	for j := 0; j < nb; j++ {
		d := j - half
		if d < 0 {
			d = -d - 1
		}
		heights[j], peaks[j] = m.sample(float64(d) / float64(max(half-1, 1)))
	}
	left := (w - nb*(barW+gap) + gap) / 2
	capC := rgbSeq(p.tint.BlendLab(colorful.Color{R: 1, G: 1, B: 1}, 0.5))

	var lines []string
	for r := 0; r < specH; r++ {
		fb := specH - 1 - r
		rowC := rgbSeq(p.accent.BlendLab(p.tint, float64(fb)/float64(max(specH-1, 1))))
		var sb strings.Builder
		sb.WriteString(strings.Repeat(" ", left))
		for j := 0; j < nb; j++ {
			cell, col := blockCell(heights[j], specH, fb), rowC
			if cell == " " && int(peaks[j]*float64(specH)) == fb && peaks[j] > 0.04 {
				cell, col = "▔", capC
			}
			sb.WriteString(col + strings.Repeat(cell, barW) + "\x1b[0m" + strings.Repeat(" ", gap))
		}
		lines = append(lines, sb.String())
	}
	for k := 0; k < reflH; k++ {
		c := rgbSeq(p.accent.BlendLab(p.bg, 0.55+0.4*float64(k+1)/float64(reflH+1)))
		var sb strings.Builder
		sb.WriteString(strings.Repeat(" ", left))
		for j := 0; j < nb; j++ {
			cell := " "
			if heights[j]*float64(specH)*0.6 > float64(k) {
				cell = "█"
				if k == 0 {
					cell = "▀"
				}
			}
			sb.WriteString(c + strings.Repeat(cell, barW) + "\x1b[0m" + strings.Repeat(" ", gap))
		}
		lines = append(lines, sb.String())
	}
	return padLines(lines, h)
}

// ---------- 2. Bars: classic analyser, lows on the left, colour sweeps across ----------

func drawBars(m model, w, h int) string {
	p := m.pal()
	nb := (w - 4) / 2
	left := (w - nb*2) / 2
	cols := make([]string, nb)
	heights, peaks := make([]float64, nb), make([]float64, nb)
	for j := 0; j < nb; j++ {
		x := float64(j) / float64(max(nb-1, 1))
		heights[j], peaks[j] = m.sample(x)
		cols[j] = rgbSeq(p.accent.BlendLab(p.tint, x))
	}
	capC := rgbSeq(p.fg)
	var lines []string
	for r := 0; r < h; r++ {
		fb := h - 1 - r
		var sb strings.Builder
		sb.WriteString(strings.Repeat(" ", left))
		for j := 0; j < nb; j++ {
			cell, col := blockCell(heights[j], h, fb), cols[j]
			if cell == " " && int(peaks[j]*float64(h)) == fb && peaks[j] > 0.04 {
				cell, col = "▁", capC
			}
			sb.WriteString(col + cell + "\x1b[0m ")
		}
		lines = append(lines, sb.String())
	}
	return padLines(lines, h)
}

// ---------- 3. LED: a hi-fi segment meter, green to yellow to red ----------

func drawLED(m model, w, h int) string {
	green, _ := colorful.Hex(m.th.Green)
	yellow, _ := colorful.Hex(m.th.Yellow)
	red, _ := colorful.Hex(m.th.Red)
	p := m.pal()
	off := rgbSeq(p.fg.BlendLab(p.bg, 0.88))
	barW, gap := 3, 1
	nb := (w - 4) / (barW + gap)
	left := (w - nb*(barW+gap) + gap) / 2
	var lines []string
	for r := 0; r < h; r++ {
		fb := h - 1 - r
		frac := float64(fb) / float64(max(h-1, 1))
		on := green
		switch {
		case frac > 0.85:
			on = red
		case frac > 0.6:
			on = yellow
		}
		onC := rgbSeq(on)
		var sb strings.Builder
		sb.WriteString(strings.Repeat(" ", left))
		for j := 0; j < nb; j++ {
			lv, pk := m.sample(float64(j) / float64(max(nb-1, 1)))
			col := off
			if int(lv*float64(h)+0.5) > fb || (int(pk*float64(h)) == fb && pk > 0.05) {
				col = onC
			}
			sb.WriteString(col + strings.Repeat("▆", barW) + "\x1b[0m" + strings.Repeat(" ", gap))
		}
		lines = append(lines, sb.String())
	}
	return padLines(lines, h)
}

// ---------- 4. Wave: an oscilloscope of the actual signal ----------

func drawWave(m model, w, h int) string {
	p := m.pal()
	cw := w - 4
	c := newCanvas(cw, h)
	wave, gain := m.an.Wave()
	dw, dh := cw*2, h*4
	mid := dh / 2
	// Start on a rising zero crossing so the trace stands still on tones.
	start := 0
	for i := 1; i < fftSize/2; i++ {
		if wave[i-1] < 0 && wave[i] >= 0 {
			start = i
			break
		}
	}
	span := fftSize / 2
	py := mid
	for x := 0; x < dw; x++ {
		v := wave[start+x*span/dw] / math.Max(gain, 0.02)
		y := mid - int(v*float64(dh/2-1))
		if x > 0 {
			c.line(x-1, py, x, y)
		}
		py = y
	}
	for x := 0; x < dw; x += 6 { // faint centre line
		c.set(x, mid)
	}
	out := c.render(func(cx, cy int) colorful.Color {
		col := p.accent.BlendLab(p.tint, float64(cx)/float64(max(cw-1, 1)))
		d := abs(float64(cy*4+2-mid)) / float64(dh/2)
		return col.BlendLab(p.fg, 0.35*(1-d)) // hotter near the centre
	})
	return indent(out, 2)
}

// ---------- 5. Orbit: a radial spectrum that pulses with the bass ----------

func drawOrbit(m model, w, h int) string {
	p := m.pal()
	c := newCanvas(w, h)
	dw, dh := w*2, h*4
	cx, cy := dw/2, dh/2
	rMax := math.Min(float64(dw)/2, float64(dh)/2) - 1
	r0 := rMax * (0.3 + 0.12*m.bass())
	spokes := 72
	for i := 0; i < spokes*2; i++ {
		// Mirror left and right, lows at the top.
		k := i
		if k >= spokes {
			k = 2*spokes - 1 - k
		}
		lv, _ := m.sample(float64(k) / float64(spokes-1))
		ang := -math.Pi/2 + 2*math.Pi*float64(i)/float64(spokes*2)
		r1 := r0 + lv*(rMax-r0)
		ca, sa := math.Cos(ang), math.Sin(ang)
		c.line(cx+int(r0*ca), cy+int(r0*sa), cx+int(r1*ca), cy+int(r1*sa))
	}
	for a := 0.0; a < 2*math.Pi; a += 0.05 { // the core ring
		c.set(cx+int((r0-2)*math.Cos(a)), cy+int((r0-2)*math.Sin(a)))
	}
	return c.render(func(x, y int) colorful.Color {
		dx, dy := float64(x*2+1-cx), float64(y*4+2-cy)
		t := (math.Hypot(dx, dy) - r0) / math.Max(rMax-r0, 1)
		return p.accent.BlendLab(p.tint, math.Max(0, math.Min(1, t)))
	})
}

// ---------- 6. Mountain: a smooth filled landscape of the spectrum ----------

func drawMountain(m model, w, h int) string {
	p := m.pal()
	cw := w - 4
	c := newCanvas(cw, h)
	dw, dh := cw*2, h*4
	for x := 0; x < dw; x++ {
		lv, _ := m.sample(float64(x) / float64(max(dw-1, 1)))
		top := dh - 1 - int(lv*float64(dh-1))
		for y := top; y < dh; y++ {
			if y == top || (x+y)%2 == 0 || y > top+3 { // crisp ridge, textured body
				c.set(x, y)
			}
		}
	}
	out := c.render(func(cx, cy int) colorful.Color {
		t := 1 - float64(cy)/float64(max(h-1, 1))
		return p.accent.BlendLab(p.tint, t)
	})
	return indent(out, 2)
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	return pad + strings.ReplaceAll(s, "\n", "\n"+pad)
}
