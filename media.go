package main

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/lucasb-eyer/go-colorful"
	xdraw "golang.org/x/image/draw"
)

// ---------- theme ----------

type Theme struct {
	Accent, Fg, Muted, Dim, Sel, Bg, Red, Green, Yellow, Magenta, Cyan string
}

// loadTheme reads Omarchy's current palette so the player follows theme switches.
func loadTheme() Theme {
	t := Theme{Accent: "#89b4fa", Fg: "#cdd6f4", Muted: "#585b70", Dim: "#6c7086", Sel: "#313244",
		Bg: "#1e1e2e", Red: "#f38ba8", Green: "#a6e3a1", Yellow: "#f9e2af", Magenta: "#f5c2e7", Cyan: "#94e2d5"}
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".local/state/omarchy/current/theme/colors.toml"))
	if err != nil {
		return t
	}
	re := regexp.MustCompile(`(?m)^\s*(\w+)\s*=\s*"(#[0-9a-fA-F]{6})"`)
	for _, m := range re.FindAllStringSubmatch(string(data), -1) {
		switch m[1] {
		case "accent":
			t.Accent = m[2]
		case "foreground":
			t.Fg = m[2]
		case "muted":
			t.Muted = m[2]
		case "dark_foreground":
			t.Dim = m[2]
		case "lighter_background":
			t.Sel = m[2]
		case "background":
			t.Bg = m[2]
		case "red":
			t.Red = m[2]
		case "green":
			t.Green = m[2]
		case "yellow":
			t.Yellow = m[2]
		case "magenta":
			t.Magenta = m[2]
		case "cyan":
			t.Cyan = m[2]
		}
	}
	return t
}

// ---------- artwork ----------

var artClient = &http.Client{Timeout: 10 * time.Second}

// fetchImage loads a cover from an http(s) URL or, for the Music app on
// macOS, from a local file path.
func fetchImage(url string) (image.Image, error) {
	if strings.HasPrefix(url, "/") {
		f, err := os.Open(url)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		img, _, err := image.Decode(f)
		return img, err
	}
	resp, err := artClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	img, _, err := image.Decode(resp.Body)
	return img, err
}

// renderArt draws the image with "▀" half blocks: two pixels per cell, so a
// cols x rows block is a square picture in a 1:2 terminal cell.
func renderArt(img image.Image, cols, rows int) []string {
	if img == nil || cols < 2 || rows < 1 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, cols, rows*2))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	lines := make([]string, rows)
	for y := 0; y < rows; y++ {
		var sb strings.Builder
		for x := 0; x < cols; x++ {
			t, b := dst.RGBAAt(x, 2*y), dst.RGBAAt(x, 2*y+1)
			fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", t.R, t.G, t.B, b.R, b.G, b.B)
		}
		sb.WriteString("\x1b[0m")
		lines[y] = sb.String()
	}
	return lines
}

// vibrantColor picks the most colourful, reasonably bright pixel of the cover
// to tint the progress bar.
func vibrantColor(img image.Image, fallback string) string {
	if img == nil {
		return fallback
	}
	small := image.NewRGBA(image.Rect(0, 0, 24, 24))
	xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	best, bestScore := colorful.Color{}, -1.0
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			c, _ := colorful.MakeColor(small.At(x, y).(color.RGBA))
			h, cc, l := c.Hcl()
			if l < 0.35 {
				continue
			}
			score := cc * (1 - abs(l-0.7))
			if score > bestScore {
				bestScore, best = score, colorful.Hcl(h, cc, l)
			}
		}
	}
	if bestScore < 0.12 {
		return fallback
	}
	h, c, l := best.Hcl()
	if l < 0.65 {
		l = 0.65
	}
	return colorful.Hcl(h, c, l).Clamped().Hex()
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func fmtTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	s := int(sec + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
