package main

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"os"
	"strings"

	"github.com/mattn/go-sixel"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/sys/unix"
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

// cellPixels returns the terminal cell size in pixels when Sixel can be used.
func cellPixels() (w, h int, ok bool) {
	switch os.Getenv("AMTUI_SIXEL") {
	case "0":
		return 0, 0, false
	case "1":
	default:
		if !strings.HasPrefix(os.Getenv("TERM"), "foot") {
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
