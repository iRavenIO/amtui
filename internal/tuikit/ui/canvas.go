package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"
)

// Package ui is what the tools' windows are drawn with: a Cell Canvas
// (blocks, lines and popovers are placed by position, which joining
// strings cannot do) that renders to ANSI text with as few Style changes
// as it can, colours, right-to-left text and wrapping.

// Style of a Cell. Colours are "#RRGGBB", or "" for the terminal's own.
type Style struct {
	FG, BG                     string
	Bold, Faint, Under, Italic bool
}

// Cell is one place on the canvas.
type Cell struct {
	R    rune
	St   Style
	wide bool // the right half of a wide character: not printed
}

type ColorMode int

const (
	ColorsOff ColorMode = iota
	Colors256
	ColorsTrue
)

type Canvas struct {
	W, H  int
	cells []Cell
}

func NewCanvas(w, h int) *Canvas {
	cv := &Canvas{W: max(w, 1), H: max(h, 1)}
	cv.cells = make([]Cell, cv.W*cv.H)
	for i := range cv.cells {
		cv.cells[i].R = ' '
	}
	return cv
}

func (cv *Canvas) In(x, y int) bool { return x >= 0 && y >= 0 && x < cv.W && y < cv.H }

func (cv *Canvas) At(x, y int) *Cell { return &cv.cells[y*cv.W+x] }

// set puts one character; a wide one takes two cells.
func (cv *Canvas) Set(x, y int, r rune, st Style) {
	if !cv.In(x, y) {
		return
	}
	// Writing over half of a wide character blanks the other half.
	if c := cv.At(x, y); c.wide && x > 0 {
		cv.At(x-1, y).R = ' '
	}
	if x+1 < cv.W && cv.At(x+1, y).wide {
		cv.At(x+1, y).R, cv.At(x+1, y).wide = ' ', false
	}
	w := runewidth.RuneWidth(r)
	if w == 2 && x+1 >= cv.W {
		r, w = ' ', 1
	}
	*cv.At(x, y) = Cell{R: r, St: st}
	if w == 2 {
		*cv.At(x+1, y) = Cell{R: ' ', St: st, wide: true}
	}
}

// text writes s from x, cut to max cells with an ellipsis, and returns the
// cells used. Right-to-left text (Persian) is shaped and put in visual
// order first.
func (cv *Canvas) Text(x, y int, s string, st Style, max int) int {
	if max <= 0 {
		return 0
	}
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r == '\r' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if runewidth.StringWidth(s) > max {
		s = runewidth.Truncate(s, max, "…")
	}
	if HasRTL(s) {
		s = Visual(s)
	}
	used := 0
	for _, r := range s {
		w := runewidth.RuneWidth(r)
		if w == 0 {
			continue
		}
		if used+w > max {
			break
		}
		cv.Set(x+used, y, r, st)
		used += w
	}
	return used
}

// textRight writes s so it ends just before x+w.
func (cv *Canvas) TextRight(x, y, w int, s string, st Style) {
	sw := min(runewidth.StringWidth(s), w)
	cv.Text(x+w-sw, y, s, st, sw)
}

// fill paints a rectangle with spaces in st.
func (cv *Canvas) Fill(x, y, w, h int, st Style) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			if cv.In(i, j) {
				*cv.At(i, j) = Cell{R: ' ', St: st}
			}
		}
	}
}

// restyle changes the Style of what is already in a rectangle.
func (cv *Canvas) Restyle(x, y, w, h int, f func(*Style)) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			if cv.In(i, j) {
				f(&cv.At(i, j).St)
			}
		}
	}
}

// box draws a rounded frame with a filled inside.
func (cv *Canvas) Box(x, y, w, h int, frame, inside Style) {
	cv.Fill(x, y, w, h, inside)
	for i := x + 1; i < x+w-1; i++ {
		cv.Set(i, y, '─', frame)
		cv.Set(i, y+h-1, '─', frame)
	}
	for j := y + 1; j < y+h-1; j++ {
		cv.Set(x, j, '│', frame)
		cv.Set(x+w-1, j, '│', frame)
	}
	cv.Set(x, y, '╭', frame)
	cv.Set(x+w-1, y, '╮', frame)
	cv.Set(x, y+h-1, '╰', frame)
	cv.Set(x+w-1, y+h-1, '╯', frame)
}

// render turns the Canvas into terminal text.
func (cv *Canvas) Render(mode ColorMode) string {
	var b strings.Builder
	for y := 0; y < cv.H; y++ {
		cur := Style{}
		for x := 0; x < cv.W; x++ {
			c := cv.At(x, y)
			if c.wide {
				continue
			}
			if mode != ColorsOff && c.St != cur {
				b.WriteString(sgr(c.St, mode))
				cur = c.St
			}
			b.WriteRune(c.R)
		}
		if mode != ColorsOff && cur != (Style{}) {
			b.WriteString("\x1b[0m")
		}
		if y < cv.H-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// plain is the Canvas as text without styles (tests).
func (cv *Canvas) Plain() string { return cv.Render(ColorsOff) }

func sgr(st Style, mode ColorMode) string {
	codes := []string{"0"}
	if st.Bold {
		codes = append(codes, "1")
	}
	if st.Faint {
		codes = append(codes, "2")
	}
	if st.Italic {
		codes = append(codes, "3")
	}
	if st.Under {
		codes = append(codes, "4")
	}
	if st.FG != "" {
		codes = append(codes, colorCode(st.FG, mode, 38))
	}
	if st.BG != "" {
		codes = append(codes, colorCode(st.BG, mode, 48))
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

func colorCode(hex string, mode ColorMode, base int) string {
	r, g, b, ok := RGB(hex)
	if !ok {
		return strconv.Itoa(base - 1) // 37/47: the terminal's default-ish
	}
	if mode == ColorsTrue {
		return fmt.Sprintf("%d;2;%d;%d;%d", base, r, g, b)
	}
	return fmt.Sprintf("%d;5;%d", base, nearest256(r, g, b))
}

// nearest256 is the closest colour of the xterm 256-colour palette (the
// 6x6x6 cube or the grey ramp).
func nearest256(r, g, b int) int {
	q := func(v int) int {
		if v < 48 {
			return 0
		}
		if v < 115 {
			return 1
		}
		return (v - 35) / 40
	}
	lv := []int{0, 95, 135, 175, 215, 255}
	cr, cg, cb := q(r), q(g), q(b)
	cube := 16 + 36*cr + 6*cg + cb
	d1 := (r-lv[cr])*(r-lv[cr]) + (g-lv[cg])*(g-lv[cg]) + (b-lv[cb])*(b-lv[cb])
	avg := (r + g + b) / 3
	gi := 23
	if avg < 238 {
		gi = max(0, (avg-3)/10)
	}
	gv := 8 + 10*gi
	d2 := (r-gv)*(r-gv) + (g-gv)*(g-gv) + (b-gv)*(b-gv)
	if d2 < d1 {
		return 232 + gi
	}
	return cube
}

// mix blends two colours: t=0 is a, t=1 is b.
func Mix(a, b string, t float64) string {
	ar, ag, ab, ok1 := RGB(a)
	br, bg, bb, ok2 := RGB(b)
	if !ok1 || !ok2 {
		return a
	}
	f := func(x, y int) int { return int(float64(x)*(1-t) + float64(y)*t + 0.5) }
	return fmt.Sprintf("#%02X%02X%02X", f(ar, br), f(ag, bg), f(ab, bb))
}

// readableOn is black or white, whichever reads better on bg.
func ReadableOn(bg string) string {
	r, g, b, ok := RGB(bg)
	if !ok {
		return ""
	}
	if 0.299*float64(r)+0.587*float64(g)+0.114*float64(b) > 150 {
		return "#000000"
	}
	return "#FFFFFF"
}

// RGB reads "#RRGGBB" (more after it is ignored, as in "#RRGGBBAA").
func RGB(hex string) (r, g, b int, ok bool) {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) < 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(hex[:6], 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v >> 16), int(v >> 8 & 0xff), int(v & 0xff), true
}
