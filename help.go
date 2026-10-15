package main

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// The "?" screen: every key the player understands, grouped. Keep it in step
// with handleKey.

type keyGroup struct {
	title string
	keys  [][2]string
}

var keyGroups = []keyGroup{
	{"Playback", [][2]string{
		{"space", "play / pause"},
		{"n  ]", "next track"},
		{"p  [", "previous (restart if > 3s in)"},
		{"→  L", "seek forward 10s"},
		{"←  H", "seek back 10s"},
		{"+  -", "volume up / down"},
		{"s", "shuffle on / off"},
		{"r", "repeat: off / all / one"},
	}},
	{"Browse", [][2]string{
		{"1-6", "jump to a library section"},
		{"tab", "switch sidebar / list"},
		{"j k  ↓ ↑", "move"},
		{"ctrl+d  ctrl+u", "half page down / up"},
		{"g  G", "top / bottom"},
		{"enter", "open / play from here"},
		{"esc  h", "back"},
		{"P", "play the whole album / playlist"},
		{"R", "refresh the queue"},
		{"/", "search"},
	}},
	{"Lyrics & visualizer", [][2]string{
		{"l", "lyrics panel"},
		{"v  f", "full-screen visualizer + lyrics"},
		{"x  z", "bigger / smaller lyrics (visualizer)"},
		{"m  M", "next / previous style (visualizer)"},
		{"1-9", "pick a style (visualizer)"},
		{"esc", "leave the visualizer"},
	}},
	{"Karaoke", [][2]string{
		{"K", "sing along: mic to speakers"},
		{",  .", "voice volume down / up"},
	}},
	{"App", [][2]string{
		{"?", "this help"},
		{":", "a command: play NAME, vol 50, seek 1:20, go albums ... (tab lists them)"},
		{"q", "quit (stops the music)"},
		{"Q", "quit and always stop the music"},
	}},
}

// needsAudio reports the keys that depend on capturing audio (PipeWire).
func needsAudio(g keyGroup, k [2]string) bool {
	return g.title == "Karaoke" || strings.Contains(k[1], "visualizer")
}

func (m model) helpView() string {
	kw := 0
	for _, g := range keyGroups {
		for _, k := range g.keys {
			kw = max(kw, lipgloss.Width(k[0]))
		}
	}
	group := func(g keyGroup) string {
		lines := []string{m.s.bold.Render(g.title)}
		for _, k := range g.keys {
			if k[0] == "q" && m.keep {
				k[1] = "quit (music keeps playing)"
			}
			if audioUnavailable != "" && needsAudio(g, k) {
				lines = append(lines, "  "+m.s.muted.Render(padRight(k[0], kw))+"  "+m.s.muted.Render(k[1]+" (not on macOS)"))
				continue
			}
			lines = append(lines, "  "+m.s.accent.Render(padRight(k[0], kw))+"  "+m.s.fg.Render(k[1]))
		}
		return strings.Join(lines, "\n")
	}
	var blocks []string
	for _, g := range keyGroups {
		blocks = append(blocks, group(g))
	}
	// Two columns when there is room, otherwise one.
	var body string
	left := strings.Join(blocks[:2], "\n\n")
	right := strings.Join(blocks[2:], "\n\n")
	if lipgloss.Width(left)+lipgloss.Width(right)+14 <= m.w {
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, "      ", right)
	} else {
		body = strings.Join(blocks, "\n\n")
	}
	foot := m.s.dim.Render("any key closes this")
	if audioUnavailable != "" {
		foot = m.s.dim.Render("Visualizer and karaoke need to capture audio, which macOS only allows with a virtual device.") + "\n" + foot
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.Accent)).
		Padding(1, 3).MaxHeight(max(1, m.h)).MaxWidth(max(1, m.w)).Render(m.gradient("Keyboard shortcuts", m.th.Accent, m.artTint) + "\n\n" + body + "\n\n" + foot)
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
}
