package main

import (
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Big lyrics for the visualizer: the current line is drawn with a real font
// into a bitmap and printed with quadrant blocks (2x2 dots per cell), so it
// can be read from across the room. Persian goes through visual() first, so
// the font only ever sees shaped letters in display order.

// lyricSizes are the heights, in rows, of one big line; 0 is plain text.
var lyricSizes = []int{0, 3, 4, 6, 8, 10}

// hiPx is the line height text is first drawn at, before it is scaled down
// to quadrant dots.
const hiPx = 160

var bigFonts struct {
	once sync.Once
	r    *bigRenderer
}

// fontFiles finds a bold face for Persian and one for Latin text.
func fontFiles() []string {
	var out []string
	for _, fam := range []string{"Vazirmatn", "Noto Sans Arabic", "Noto Naskh Arabic", "Noto Sans", "DejaVu Sans", "Liberation Sans"} {
		for _, style := range []string{"Bold", "SemiBold", "Regular"} {
			b, err := exec.Command("fc-list", "-f", "%{file}\n", fam+":style="+style).Output()
			if err != nil {
				continue
			}
			if f := strings.SplitN(strings.TrimSpace(string(b)), "\n", 2)[0]; f != "" {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// bigRenderer draws text at hiPx, falling back across fonts per letter.
type bigRenderer struct {
	mu    sync.Mutex
	fonts []*sfnt.Font
	faces []font.Face
	asc   int
	buf   sfnt.Buffer
}

func loadBigRenderer() *bigRenderer {
	bigFonts.once.Do(func() {
		r := &bigRenderer{}
		for _, path := range fontFiles() {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			f, err := opentype.Parse(data)
			if err != nil {
				continue
			}
			face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: hiPx * 0.7, DPI: 72, Hinting: font.HintingNone})
			if err != nil {
				continue
			}
			if len(r.faces) == 0 {
				r.asc = face.Metrics().Ascent.Ceil()
			}
			r.fonts, r.faces = append(r.fonts, f), append(r.faces, face)
		}
		if len(r.faces) > 0 {
			bigFonts.r = r
		}
	})
	return bigFonts.r
}

func (r *bigRenderer) faceFor(c rune) font.Face {
	for i, f := range r.fonts {
		if g, err := f.GlyphIndex(&r.buf, c); err == nil && g != 0 {
			return r.faces[i]
		}
	}
	return r.faces[0]
}

// width is the advance width of an already visual-order string, in hi pixels.
func (r *bigRenderer) width(s string) int {
	var w fixed.Int26_6
	for _, c := range s {
		a, _ := r.faceFor(c).GlyphAdvance(c)
		w += a
	}
	return w.Ceil()
}

func (r *bigRenderer) draw(s string) *image.Alpha {
	img := image.NewAlpha(image.Rect(0, 0, max(1, r.width(s)), hiPx*3/2))
	d := font.Drawer{Dst: img, Src: image.Opaque, Dot: fixed.P(0, r.asc+hiPx/4)}
	for _, c := range s {
		d.Face = r.faceFor(c)
		d.DrawString(string(c))
	}
	return img
}

// inkRows is the vertical extent that has any ink, as [top, bottom).
func inkRows(img *image.Alpha) (int, int) {
	top, bot := -1, -1
	for y := 0; y < img.Rect.Dy(); y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+img.Rect.Dx()]
		for _, a := range row {
			if a > 40 {
				if top < 0 {
					top = y
				}
				bot = y + 1
				break
			}
		}
	}
	return top, bot
}

// quadrants samples the area of img between rows y0 and y1 into cols x rows
// block characters, each holding 2x2 dots.
func quadrants(img *image.Alpha, y0, y1, cols, rows int) []string {
	g := []rune(" ▘▝▀▖▌▞▛▗▚▐▜▄▙▟█")
	fw := float64(img.Rect.Dx()) / float64(cols*2)
	fh := float64(y1-y0) / float64(rows*2)
	dot := func(dx, dy int) bool {
		xa, xb := int(float64(dx)*fw), max(int(float64(dx+1)*fw), int(float64(dx)*fw)+1)
		ya, yb := y0+int(float64(dy)*fh), max(y0+int(float64(dy+1)*fh), y0+int(float64(dy)*fh)+1)
		xb, yb = min(xb, img.Rect.Dx()), min(yb, y1)
		sum, n := 0, 0
		for y := ya; y < yb; y++ {
			for x := xa; x < xb; x++ {
				sum += int(img.Pix[y*img.Stride+x])
				n++
			}
		}
		return n > 0 && sum*100 > 255*n*40
	}
	lines := make([]string, rows)
	for y := 0; y < rows; y++ {
		var sb strings.Builder
		for x := 0; x < cols; x++ {
			bits := 0
			for i, p := range [4][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
				if dot(2*x+p[0], 2*y+p[1]) {
					bits |= 1 << i
				}
			}
			sb.WriteRune(g[bits])
		}
		lines[y] = sb.String()
	}
	return lines
}

// bigLyric lays one lyric line out in big letters within maxCols x maxRows,
// wrapping on words and shrinking only when it has to. The letters' ink, not
// the font's line height, fills the rows; wrapped lines share one scale.
func bigLyric(text string, rows, maxCols, maxRows int) []string {
	r := loadBigRenderer()
	words := strings.Fields(text)
	if r == nil || len(words) == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	top, bot := inkRows(r.draw(visual(text)))
	if top < 0 {
		return nil
	}
	inkH := float64(bot - top)
	for ; rows >= 2; rows-- {
		// A quadrant dot is half as wide as it is tall, so one column spans
		// as many hi pixels across as one dot does down.
		px := inkH / float64(rows*2)
		colsOf := func(s string) int { return int(math.Ceil(float64(r.width(visual(s))) / px / 2)) }
		var lines []string
		cur, fits := "", true
		for _, w := range words {
			try := strings.TrimSpace(cur + " " + w)
			if colsOf(try) <= maxCols {
				cur = try
				continue
			}
			if cur == "" {
				fits = false // one word wider than the screen
				break
			}
			lines, cur = append(lines, cur), w
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		if !fits || len(lines)*rows+len(lines)-1 > maxRows {
			continue
		}
		var out []string
		for i, l := range lines {
			if i > 0 {
				out = append(out, "") // a gap between wrapped lines
			}
			out = append(out, quadrants(r.draw(visual(l)), top, bot, colsOf(l), rows)...)
		}
		return out
	}
	return nil
}

func lyricSizeFile() string { return filepath.Join(dataDir(), "lyrics-size") }

func loadLyricSize() int {
	data, err := os.ReadFile(lyricSizeFile())
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 0 || n >= len(lyricSizes) {
		return 0
	}
	return n
}

func saveLyricSize(n int) {
	os.MkdirAll(dataDir(), 0o755)
	os.WriteFile(lyricSizeFile(), []byte(strconv.Itoa(n)+"\n"), 0o644)
}
