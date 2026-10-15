package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"gitlab.com/koushamad/amtui/internal/tuikit/cmdline"
	"gitlab.com/koushamad/amtui/internal/tuikit/ui"
)

// The command line (: as in vim), as in caltui, contui and mailtui: a
// command with a menu of what fits as you type (tab or ↑↓ choose, enter
// takes), the history on ↑ when the line is empty.

var playerCommands = [][2]string{
	{"play [SONG|ALBUM|PLAYLIST]", "play what a search finds first; alone: resume"},
	{"pause", "pause"},
	{"next", "the next track (also n)"},
	{"prev", "the previous track (also p)"},
	{"seek SECONDS|M:SS", "+30 and -10 move; 1:20 goes there"},
	{"vol 0-100", "the volume"},
	{"shuffle", "shuffle on / off (also s)"},
	{"repeat", "repeat: off / all / one (also r)"},
	{"search TEXT", "search Apple Music (also /)"},
	{"go SECTION", "a library section: recent, playlists, albums, songs, queue"},
	{"open NAME", "open (or play) an item of the list by name"},
	{"lyrics", "the lyrics panel (also l)"},
	{"viz", "the full-screen visualizer (also v)"},
	{"karaoke", "sing along (also K)"},
	{"help", "every key (also ?)"},
	{"q", "quit (the music stops; :q! keeps it playing with --keep)"},
}

func cmdNames() []string {
	var out []string
	for _, c := range playerCommands {
		out = append(out, strings.Fields(c[0])[0])
	}
	return out
}

func cmdHistoryPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return dir + "/amtui/history"
}

// Suggest is amtui's side of the command line.
func (m model) Suggest(l *cmdline.Line) ([]cmdline.Suggestion, int) {
	word, from, _, fields := l.Word()
	if len(fields) == 0 || len(fields) == 1 && word != "" {
		var opts []cmdline.Suggestion
		for _, c := range playerCommands {
			n := strings.Fields(c[0])[0]
			opts = append(opts, cmdline.Suggestion{Insert: n, Label: n, Detail: c[1]})
		}
		return cmdline.Match(opts, word), from
	}
	before := l.Before()
	start := len([]rune(fields[0])) + 1
	rest := strings.TrimSpace(string([]rune(before)[min(start, len([]rune(before))):]))
	switch strings.ToLower(fields[0]) {
	case "go":
		var opts []cmdline.Suggestion
		for _, s := range sections {
			if s.kind != "search" {
				opts = append(opts, cmdline.Suggestion{Insert: s.kind, Label: s.kind, Detail: s.title})
			}
		}
		return cmdline.Match(opts, word), from
	case "open", "play":
		v := m.cur()
		if v == nil {
			return nil, from
		}
		var out []cmdline.Suggestion
		q := strings.ToLower(rest)
		for i, it := range v.items {
			if q != "" && !strings.Contains(strings.ToLower(it.Name+" "+it.Artist), q) {
				continue
			}
			ins := it.Name
			if strings.ContainsAny(ins, ` "'`) {
				ins = `"` + strings.ReplaceAll(ins, `"`, `\"`) + `"`
			}
			out = append(out, cmdline.Suggestion{Insert: ins, Label: it.Name, Detail: it.Artist, ID: strconv.Itoa(i)})
			if len(out) == 100 {
				break
			}
		}
		return out, start
	case "vol":
		return cmdline.Match([]cmdline.Suggestion{{Insert: "25", Label: "25"}, {Insert: "50", Label: "50"}, {Insert: "75", Label: "75"}, {Insert: "100", Label: "100"}}, word), from
	}
	return nil, from
}

// Hint is what the typed command takes.
func (m model) Hint(text string) string {
	f := strings.Fields(text)
	if len(f) == 0 {
		return "a command: play, pause, next, search, go, open, vol, help ...  (tab or ↑↓ choose, enter takes)"
	}
	for _, c := range playerCommands {
		if strings.Fields(c[0])[0] == strings.ToLower(f[0]) {
			return c[0] + ": " + c[1]
		}
	}
	return ""
}

// runCommand does a command line.
func (m model) runCommand(line string) (tea.Model, tea.Cmd) {
	args, err := cmdline.SplitArgs(line)
	if err != nil || len(args) == 0 {
		if err != nil {
			m.flash = err.Error()
			return m, flashAfter()
		}
		return m, nil
	}
	name, rest := strings.ToLower(args[0]), args[1:]
	arg := strings.Join(rest, " ")
	say := func(s string) (tea.Model, tea.Cmd) {
		m.flash = s
		return m, flashAfter()
	}
	switch name {
	case "q", "quit", "x", "wq":
		m.an.Stop()
		m.kar.Stop()
		m.stopOnExit = !m.keep
		return m, tea.Quit
	case "q!":
		m.an.Stop()
		m.kar.Stop()
		m.stopOnExit = false
		return m, tea.Quit
	case "help", "h", "?":
		m.showHelp = true
		return m, nil
	}
	if !m.ready {
		return say("the player is still starting")
	}
	switch name {
	case "pause":
		if m.st.St == stPlaying {
			return m, m.call("toggle")
		}
		return m, nil
	case "play":
		if arg == "" {
			if m.st.St != stPlaying {
				return m, m.call("toggle")
			}
			return m, nil
		}
		if v := m.cur(); v != nil {
			if id, ok := m.cmd.Picked[arg]; ok {
				if i, err := strconv.Atoi(id); err == nil && i < len(v.items) {
					return m.openItem(v, i, true)
				}
			}
		}
		b := m.b
		m.flash = "searching for " + arg + "…"
		return m, func() tea.Msg {
			said, err := playSearch(b, "", arg)
			if err != nil {
				return flashMsgText(err.Error())
			}
			return flashMsgText(said)
		}
	case "next", "n":
		return m, m.call("next")
	case "prev", "previous", "p":
		return m, m.call("prev")
	case "seek":
		return m.seekTo(arg)
	case "vol", "volume":
		n, err := strconv.Atoi(strings.TrimSuffix(arg, "%"))
		if err != nil || n < 0 || n > 100 {
			return say("vol takes 0 to 100")
		}
		return m, m.call("vol", float64(n)/100-m.st.Vol)
	case "shuffle":
		return m, m.call("shuffle")
	case "repeat":
		return m, m.call("repeat")
	case "search", "s", "find":
		if arg == "" {
			return say("search for what?")
		}
		m.loading = true
		m.section = len(sections) - 1
		m.focus = 1
		return m, m.search(arg)
	case "go", "section":
		for i, s := range sections {
			if strings.EqualFold(s.kind, arg) || strings.EqualFold(s.title, arg) {
				m.focus = 1
				return m.openSection(i)
			}
		}
		return say("no section " + arg)
	case "open":
		v := m.cur()
		if v == nil || len(v.items) == 0 {
			return say("nothing listed to open")
		}
		if id, ok := m.cmd.Picked[arg]; ok {
			if i, err := strconv.Atoi(id); err == nil && i < len(v.items) {
				return m.openItem(v, i, false)
			}
		}
		q := strings.ToLower(arg)
		for i, it := range v.items {
			if strings.Contains(strings.ToLower(it.Name), q) {
				return m.openItem(v, i, false)
			}
		}
		return say("nothing here is called " + arg)
	case "lyrics":
		m.showLyr = !m.showLyr
		return m, nil
	case "viz", "visualizer":
		if audioUnavailable != "" {
			return say("visualizer: " + audioUnavailable)
		}
		return m.toggleViz()
	case "karaoke":
		if audioUnavailable != "" {
			return say("karaoke: " + audioUnavailable)
		}
		return m.toggleKaraoke()
	}
	return say(fmt.Sprintf("no command %q; :help lists the keys, : and tab the commands", name))
}

// openItem selects an item; enter's action (open an album, play a song),
// or with play, plays an album or playlist whole.
func (m model) openItem(v *view, i int, play bool) (tea.Model, tea.Cmd) {
	v.cursor = i
	m.focus = 1
	it := v.items[i]
	if it.isContainer() {
		if play {
			return m, m.call("playContainer", it.Type, it.ID, 0)
		}
		m.loading = true
		return m, m.loadTracks(it)
	}
	return m, m.playFrom(v, i)
}

// seekTo: "+30", "-10" move; "1:20" or "80" go there.
func (m model) seekTo(arg string) (tea.Model, tea.Cmd) {
	arg = strings.TrimSpace(arg)
	rel := strings.HasPrefix(arg, "+") || strings.HasPrefix(arg, "-")
	secs := 0.0
	if mm, ss, ok := strings.Cut(strings.TrimLeft(arg, "+-"), ":"); ok {
		a, err1 := strconv.Atoi(mm)
		b, err2 := strconv.Atoi(ss)
		if err1 != nil || err2 != nil {
			m.flash = "seek takes seconds or M:SS"
			return m, flashAfter()
		}
		secs = float64(a*60 + b)
	} else {
		n, err := strconv.Atoi(strings.TrimLeft(arg, "+-"))
		if err != nil {
			m.flash = "seek takes seconds or M:SS"
			return m, flashAfter()
		}
		secs = float64(n)
	}
	if strings.HasPrefix(arg, "-") {
		secs = -secs
	}
	if !rel {
		secs -= m.st.T
	}
	return m, m.call("seek", secs)
}

type cmdFlash string

func flashMsgText(s string) tea.Msg { return cmdFlash(s) }

// overlayCmdline draws the command line over the frame's last lines (the
// rows it uses: its line, the hint, the menu).
func (m model) overlayCmdline(frame string) string {
	lines := strings.Split(frame, "\n")
	h := min(12, len(lines))
	cv := ui.NewCanvas(m.w, h)
	m.cmd.Draw(cv, m.th.Sel, m.th.Accent)
	rendered := strings.Split(cv.Render(colorMode()), "\n")
	for y := 0; y < h; y++ {
		used := false
		for x := 0; x < m.w; x++ {
			if c := cv.At(x, y); c.R != ' ' || c.St != (ui.Style{}) {
				used = true
				break
			}
		}
		if used {
			lines[len(lines)-h+y] = rendered[y]
		}
	}
	return strings.Join(lines, "\n")
}

func colorMode() ui.ColorMode {
	switch {
	case os.Getenv("NO_COLOR") != "":
		return ui.ColorsOff
	case strings.Contains(os.Getenv("COLORTERM"), "truecolor") || strings.Contains(os.Getenv("COLORTERM"), "24bit"):
		return ui.ColorsTrue
	}
	return ui.Colors256
}
