package main

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"os"
	"strings"
	"time"

	"github.com/mattn/go-sixel"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Sixel cover art. Half blocks give a 2-pixels-per-cell picture; foot speaks
// Sixel, so where it is available the real cover is drawn at full resolution.
//
// Bubble Tea only rewrites lines that changed, and any text written over a
// Sixel image erases it. So the image is attached to the END of the last line
// the art covers (save cursor, jump to the art, draw, restore cursor), and
// that line carries a marker derived from all the lines under the art: when
// any of them changes, the last line changes too, is rewritten after them,
// and the picture is drawn again on top.

// probeSixel asks the terminal what it supports (DA1) and reports whether
// Sixel graphics is among it. foot often runs with TERM=xterm-256color, so
// the name alone is not enough. Call it before the TUI owns the terminal.
func probeSixel() bool {
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if !term.IsTerminal(in) || !term.IsTerminal(out) {
		return false
	}
	old, err := term.MakeRaw(in)
	if err != nil {
		return false
	}
	defer term.Restore(in, old)
	if _, err := os.Stdout.WriteString("\x1b[c"); err != nil {
		return false
	}
	var reply []byte
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		fds := []unix.PollFd{{Fd: int32(in), Events: unix.POLLIN}}
		if n, err := unix.Poll(fds, int(time.Until(deadline).Milliseconds())+1); n <= 0 || err != nil {
			break
		}
		buf := make([]byte, 128)
		n, err := unix.Read(in, buf)
		if n <= 0 || err != nil {
			break
		}
		reply = append(reply, buf[:n]...)
		if ok, done := parseDA1(reply); done {
			return ok
		}
	}
	return false
}

// parseDA1 reads a primary device attributes reply, ESC [ ? 62 ; 4 ; ... c,
// where attribute 4 means Sixel. done is false until the reply is complete.
func parseDA1(b []byte) (sixel, done bool) {
	i := bytes.Index(b, []byte("\x1b[?"))
	if i < 0 {
		return false, false
	}
	rest := b[i+3:]
	j := bytes.IndexByte(rest, 'c')
	if j < 0 {
		return false, false
	}
	for _, p := range strings.Split(string(rest[:j]), ";") {
		if p == "4" {
			return true, true
		}
	}
	return false, true
}

// sixelByName recognises terminals known to draw Sixel from their name alone.
// Ghostty is not on the list: it does not draw Sixel. Anything else that does
// is found by the DA1 probe, or can be forced with AMTUI_SIXEL=1.
func sixelByName(termName, termProgram string) bool {
	if strings.HasPrefix(termName, "foot") {
		return true
	}
	switch termProgram {
	case "iTerm.app", "WezTerm":
		return true
	}
	return false
}

// cellPixels returns the terminal cell size in pixels when Sixel can be used.
func cellPixels() (w, h int, ok bool) {
	switch os.Getenv("AMTUI_SIXEL") {
	case "0":
		return 0, 0, false
	case "1":
	default:
		if !sixelByName(os.Getenv("TERM"), os.Getenv("TERM_PROGRAM")) {
			return 0, 0, false
		}
	}
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Xpixel == 0 || ws.Col == 0 || ws.Row == 0 {
		return 0, 0, false
	}
	return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row), true
}

func encodeSixel(img image.Image, pw, ph int) string {
	if img == nil || pw < 6 || ph < 6 {
		return ""
	}
	dst := image.NewRGBA(image.Rect(0, 0, pw, ph))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	var buf bytes.Buffer
	enc := sixel.NewEncoder(&buf)
	enc.Dither = true
	if err := enc.Encode(dst); err != nil {
		return ""
	}
	return strings.TrimRight(buf.String(), "\n")
}

// encodeSixelImage encodes a picture as is, without scaling or dithering, so
// text keeps its edges; fully transparent pixels leave the screen showing.
func encodeSixelImage(img image.Image) string {
	var buf bytes.Buffer
	enc := sixel.NewEncoder(&buf)
	enc.Transparent = true
	if err := enc.Encode(img); err != nil {
		return ""
	}
	return strings.TrimRight(buf.String(), "\n")
}

// sixelArtDims fits a square picture into at most cols x maxRows cells.
func (m model) sixelArtDims(cols, maxRows int) (c, r, side int) {
	side = cols * m.cellW
	if maxPx := maxRows * m.cellH; side > maxPx {
		side = maxPx
	}
	side -= side % 6 // whole Sixel bands, so the image never spills a row
	c = (side + m.cellW - 1) / m.cellW
	r = (side + m.cellH - 1) / m.cellH
	return c, r, side
}

func (m model) sixelFor(side int) string {
	key := fmt.Sprintf("%s@%d", m.artURL, side)
	if s, ok := m.sixelCache[key]; ok {
		return s
	}
	s := encodeSixel(m.artImg, side, side)
	m.sixelCache[key] = s
	return s
}

// overlaySixel attaches the picture to the frame; x, y are 0-based cells.
func overlaySixel(frame string, x, y, rows int, data string) string {
	lines := strings.Split(frame, "\n")
	last := y + rows - 1
	if data == "" || y < 0 || last >= len(lines) {
		return frame
	}
	h := fnv.New32a()
	for _, l := range lines[y : last+1] {
		h.Write([]byte(l))
	}
	marker := fmt.Sprintf("\x1b[%dC", h.Sum32()%97+1) // undone by the restore below
	lines[last] += "\x1b7" + fmt.Sprintf("\x1b[%d;%dH", y+1, x+1) + data + marker + "\x1b8"
	return strings.Join(lines, "\n")
}
