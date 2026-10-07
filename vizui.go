package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// Full-screen mode: a spectrum of what is actually playing, with a fading
// reflection, over the song's synced lyrics. Nothing else.

type vizTickMsg struct{}

func vizTick() tea.Cmd {
	return tea.Tick(33*time.Millisecond, func(time.Time) tea.Msg { return vizTickMsg{} })
}

func (m model) toggleViz() (tea.Model, tea.Cmd) {
	m.viz = !m.viz
	if m.viz {
		m.an.Start()
		return m, vizTick()
	}
	m.an.Stop()
	return m, nil
}

// toggleKaraoke starts or stops the mic loopback. Turning it on also opens
// the full-screen lyrics, which is where one sings from.
func (m model) toggleKaraoke() (tea.Model, tea.Cmd) {
	if m.kar.On() {
		m.kar.Stop()
		m.flash = "karaoke off"
		return m, flashAfter()
	}
	if err := m.kar.Start(); err != nil {
		m.flash = "karaoke: " + err.Error()
		return m, flashAfter()
	}
	m.flash = "karaoke on: use headphones to avoid feedback"
	if !m.viz {
		mm, cmd := m.toggleViz()
		return mm, tea.Batch(cmd, flashAfter())
	}
	return m, flashAfter()
}

// karaokeBar is the mic strip under the title: voice volume and a live level meter.
func (m model) karaokeBar(w int) string {
	if !m.kar.On() {
		return ""
	}
	red := lipgloss.NewStyle().Foreground(lipgloss.Color(m.th.Red)).Bold(true)
	g := m.kar.Gain()
	gw := 10
	n := int(math.Round(g / maxMicGain * float64(gw)))
	vol := m.s.accent.Render(strings.Repeat("▰", n)) + m.s.muted.Render(strings.Repeat("▱", gw-n)) +
		m.s.dim.Render(fmt.Sprintf(" %d%%", int(math.Round(g*100))))

	const lw = 24
	lv := int(math.Round(m.kar.Level() * lw))
	var meter strings.Builder
	for i := 0; i < lw; i++ {
		c := m.th.Green
		if i >= lw*3/4 {
			c = m.th.Red
		} else if i >= lw/2 {
			c = m.th.Yellow
		}
		if i < lv {
			meter.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render("▮"))
		} else {
			meter.WriteString(m.s.muted.Render("▯"))
		}
	}
	bar := red.Render("\U000F036C KARAOKE") + m.s.muted.Render("   voice ") + vol +
		m.s.muted.Render("   ") + meter.String()
	return lipgloss.PlaceHorizontal(w, lipgloss.Center, bar)
}

// now interpolates the playback position between state polls so lyrics and
// the progress bar move smoothly.
func (m model) now() float64 {
	t := m.st.T
	if m.st.St == stPlaying && !m.stAt.IsZero() {
		t += time.Since(m.stAt).Seconds()
	}
	if m.st.Dur > 0 && t > m.st.Dur {
		t = m.st.Dur
	}
	return t
}

func (m model) useSixel() bool {
	return m.sixelOK && !m.viz && m.rightW() > 0 && m.artImg != nil && m.st.Np != nil
}

func (m model) artMaxRows(h int) int { return h * 60 / 100 }

// stepBars moves the drawn bars toward the analyser's levels: fast attack,
// gravity on the way down, and peak caps that hang a moment before falling.
func (m model) stepBars() {
	target, live := m.an.Bands()
	if !live && m.st.St == stPlaying && m.an.cmd == nil {
		// No capture tool at all: a gentle synthetic motion instead.
		t := float64(time.Now().UnixMilli()) / 1000
		for i := range target {
			x := float64(i) / numBands
			target[i] = 0.25 + 0.2*math.Sin(t*3.1+x*9) + 0.15*math.Sin(t*5.3-x*17)*(1-x)
		}
	}
	for i := range m.bars {
		v := target[i]
		if v > m.bars[i] {
			m.bars[i] += (v - m.bars[i]) * 0.65
		} else {
			m.bars[i] -= math.Max(0.012, (m.bars[i]-v)*0.18)
			if m.bars[i] < 0 {
				m.bars[i] = 0
			}
		}
		if m.bars[i] >= m.peaks[i] {
			m.peaks[i] = m.bars[i] + 0.02
		} else {
			m.peaks[i] -= 0.008
		}
	}
}

func rgbSeq(c colorful.Color) string {
	r, g, b := c.Clamped().RGB255()
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, b)
}

func (m model) vizView() string {
	w, h := m.w, m.h
	np := m.st.Np

	title := m.s.dim.Render("nothing playing")
	if np != nil {
		title = lipgloss.NewStyle().Foreground(lipgloss.Color(m.artTint)).Bold(true).Render(truncate(np.Name, w/2)) +
			m.s.muted.Render("  ·  ") + m.s.fg.Render(truncate(np.Artist, w/3))
	}
	lyrH := 9
	if h < 30 {
		lyrH = 5
	}
	// Big lyrics take the room they need and leave the spectrum at least 4 rows.
	big := m.bigLines(w-4, h-3-2-4-4)
	if big != nil {
		lyrH = len(big) + 4
	}
	areaH := h - 3 - lyrH - 2
	if areaH < 4 {
		areaH = 4
	}
	st := vizStyles[m.vizStyle%len(vizStyles)]
	area := st.draw(m, w, areaH)

	src := ""
	if m.lyricsSrc != "" {
		src = m.s.muted.Render("lyrics: " + m.lyricsSrc + "   ·   ")
	}
	help := src + m.s.muted.Render(fmt.Sprintf("%s  ", st.name)) +
		m.s.accent.Render("z/x") + m.s.muted.Render(" text size   ·   ") +
		m.s.accent.Render("m") + m.s.muted.Render(" / ") + m.s.accent.Render(fmt.Sprintf("1-%d", len(vizStyles))) + m.s.muted.Render(" style   ·   ") +
		karaokeHelp(m) +
		m.s.accent.Render("v") + m.s.muted.Render(" / ") + m.s.accent.Render("esc") + m.s.muted.Render(" back   ·   ") +
		m.s.accent.Render("space") + m.s.muted.Render(" play/pause   ·   ") + m.s.accent.Render("n/p") + m.s.muted.Render(" next/prev   ·   ") + m.s.accent.Render("?") + m.s.muted.Render(" all keys")
	return lipgloss.JoinVertical(lipgloss.Left,
		"",
		lipgloss.PlaceHorizontal(w, lipgloss.Center, title),
		m.karaokeBar(w),
		area,
		m.vizLyricsOrBig(w, lyrH, big),
		m.vizProgress(w),
		lipgloss.PlaceHorizontal(w, lipgloss.Center, ansi.Truncate(help, w, "…")),
	)
}

// lyricIndex is the line being sung, -1 before the first one or when the
// lyrics are not time-synced.
func (m model) lyricIndex() int {
	if len(m.lyrics) == 0 || m.lyrics[0].At < 0 {
		return -1
	}
	cur := -1
	t := m.now()
	for i, l := range m.lyrics {
		if l.At <= t+0.25 {
			cur = i
		}
	}
	return cur
}

// bigLines renders the current lyric line in big letters, or returns nil
// when big text is off, the lyrics are not synced, or it cannot be drawn.
// Results are cached: this runs on every animation frame.
func (m model) bigLines(maxCols, maxRows int) []string {
	if m.lyrSize == 0 || m.st.Np == nil || len(m.lyrics) == 0 || m.lyrics[0].At < 0 || maxRows < 2 {
		return nil
	}
	i := max(m.lyricIndex(), 0) // before the first line, show what comes next
	text := m.lyrics[i].Text
	if strings.TrimSpace(text) == "" {
		text = "..."
	}
	key := fmt.Sprintf("%s|%d|%d|%d", text, lyricSizes[m.lyrSize], maxCols, maxRows)
	if l, ok := m.bigCache[key]; ok {
		return l
	}
	l := bigLyric(text, lyricSizes[m.lyrSize], maxCols, maxRows)
	if l == nil {
		l = []string{} // cache the failure too; the caller falls back to plain text
	}
	m.bigCache[key] = l
	return l
}

func (m model) vizLyricsOrBig(w, h int, big []string) string {
	if len(big) == 0 {
		return m.vizLyrics(w, h)
	}
	cur := m.lyricIndex()
	line := func(i int) string {
		if i < 0 || i >= len(m.lyrics) {
			return ""
		}
		return lipgloss.PlaceHorizontal(w, lipgloss.Center, m.s.dim.Render(truncate(m.lyrics[i].Text, w-8)))
	}
	tint := lipgloss.NewStyle().Foreground(lipgloss.Color(m.artTint))
	out := []string{line(cur - 1), ""}
	if cur < 0 {
		out[0] = ""
	}
	for _, l := range big {
		out = append(out, lipgloss.PlaceHorizontal(w, lipgloss.Center, tint.Render(l)))
	}
	out = append(out, "", line(max(cur, 0)+1))
	return strings.Join(out, "\n")
}

// vizLyrics shows the current line bright in the middle, its neighbours
// fading out above and below.
func (m model) vizLyrics(w, h int) string {
	lines := make([]string, h)
	mid := h / 2
	center := func(st lipgloss.Style, s string) string {
		return lipgloss.PlaceHorizontal(w, lipgloss.Center, st.Render(truncate(s, w-8)))
	}
	if m.st.Np == nil || len(m.lyrics) == 0 {
		msg := "♪  instrumental  ♪"
		if m.st.Np != nil && m.lyricsCid != "" && m.lyrics == nil {
			msg = "♪"
		}
		lines[mid] = center(m.s.dim, msg)
		return strings.Join(lines, "\n")
	}
	cur := -1
	synced := m.lyrics[0].At >= 0
	if synced {
		t := m.now()
		for i, l := range m.lyrics {
			if l.At <= t+0.25 {
				cur = i
			}
		}
	}
	tint, _ := colorful.Hex(m.artTint)
	fg, _ := colorful.Hex(m.th.Fg)
	bg, _ := colorful.Hex(m.th.Bg)
	for row := 0; row < h; row++ {
		i := cur + row - mid
		if !synced {
			i = row
		}
		if i < 0 || i >= len(m.lyrics) {
			continue
		}
		text := m.lyrics[i].Text
		if text == "" {
			text = "♪"
		}
		if i == cur {
			lines[row] = center(lipgloss.NewStyle().Foreground(lipgloss.Color(tint.Hex())).Bold(true), "  "+text+"  ")
			continue
		}
		d := math.Abs(float64(row - mid))
		c := fg.BlendLab(bg, math.Min(0.85, 0.25+0.17*d)).Clamped().Hex()
		lines[row] = center(lipgloss.NewStyle().Foreground(lipgloss.Color(c)), text)
	}
	return strings.Join(lines, "\n")
}

func (m model) vizProgress(w int) string {
	tl, tr := fmtTime(m.now()), fmtTime(m.st.Dur)
	barW := w - 8 - lipgloss.Width(tl) - lipgloss.Width(tr)
	return lipgloss.PlaceHorizontal(w, lipgloss.Center, m.s.dim.Render(tl)+"  "+m.progress(barW)+"  "+m.s.dim.Render(tr))
}

func karaokeHelp(m model) string {
	if m.kar.On() {
		return m.s.accent.Render(",/.") + m.s.muted.Render(" voice vol   ·   ") + m.s.accent.Render("K") + m.s.muted.Render(" karaoke off   ·   ")
	}
	return m.s.accent.Render("K") + m.s.muted.Render(" karaoke   ·   ")
}
