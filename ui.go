package main

import (
	"fmt"
	"gitlab.com/koushamad/amtui/internal/tuikit/cmdline"
	"image"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lucasb-eyer/go-colorful"
)

// ---------- data ----------

type Item struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	Dur    int    `json:"dur"`
	Art    string `json:"art"`
	Cid    string `json:"cid"`
	Count  int    `json:"count"`
}

func (it Item) isContainer() bool {
	switch it.Type {
	case "library-playlists", "playlists", "library-albums", "albums":
		return true
	}
	return false
}

type State struct {
	Auth    bool    `json:"auth"`
	St      int     `json:"st"`
	T       float64 `json:"t"`
	Dur     float64 `json:"dur"`
	Vol     float64 `json:"vol"`
	Shuffle int     `json:"shuffle"`
	Repeat  int     `json:"repeat"`
	Pos     int     `json:"pos"`
	Len     int     `json:"len"`
	Np      *Item   `json:"np"`
	Sf      string  `json:"sf"`
}

const (
	stPlaying = 2
	stLoading = 1
	stWaiting = 8
)

type section struct {
	icon, title, kind string
}

var sections = []section{
	{"\U000F02DA", "Recently Played", "recent"},
	{"\U000F0CB8", "Playlists", "playlists"},
	{"\U000F0025", "Albums", "albums"},
	{"\U000F0388", "Songs", "songs"},
	{"\U000F0411", "Up Next", "queue"},
	{"\U000F0349", "Search", "search"},
}

type view struct {
	title      string
	kind       string
	items      []Item
	cursor     int
	offset     int
	parentType string
	parentID   string
}

// ---------- messages ----------

type (
	engineMsg struct {
		b    Player
		auth bool
		err  error
	}
	stateMsg struct {
		st  State
		err error
	}
	listMsg struct {
		v    *view
		push bool
		err  error
	}
	artMsg struct {
		url string
		img image.Image
	}
	lyricsMsg struct {
		key   string
		lines []LyricLine
		src   string
	}
	actionMsg struct{ err error }
	tickMsg   time.Time
	flashMsg  struct{}
)

// ---------- model ----------

type model struct {
	b Player

	keep       bool // --keep: q quits but the music keeps playing
	stopOnExit bool
	th         Theme
	s          styles

	w, h    int
	ready   bool
	fatal   string
	flash   string
	loading bool
	frame   int
	polling bool

	section int
	focus   int // 0 = sidebar, 1 = list
	stack   []*view

	st State

	artURL   string
	artImg   image.Image
	artTint  string
	artCache map[string][]string

	lyrics    []LyricLine
	lyricsCid string // the track the lyrics belong to
	lyricsSrc string
	showLyr   bool

	searching bool
	input     textinput.Model
	spin      spinner.Model

	// Sixel cover art (foot): cell size in pixels, encoded images by size.
	sixelOK      bool
	cellW, cellH int
	sixelCache   map[string]string

	// Full-screen visualizer.
	viz      bool
	vizStyle int
	an       *Analyzer
	bars     []float64
	peaks    []float64
	stAt     time.Time // when st was polled, to interpolate the position

	kar *Karaoke // mic → speakers while the music plays

	showHelp bool // the "?" shortcut screen

	cmd     *cmdline.Line // the : command line
	cmdOpen bool

	// Big lyrics in the visualizer: an index into lyricSizes, and rendered lines.
	lyrSize  int
	bigCache map[string]*bigBlock
}

type styles struct {
	fg, muted, dim, accent, sel, bold lipgloss.Style
}

func newModel() model {
	th := loadTheme()
	in := textinput.New()
	in.Placeholder = "songs, albums, playlists…"
	in.Prompt = "\U000F0349  "
	in.CharLimit = 120
	in.PromptStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(th.Accent))
	in.TextStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(th.Fg))
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot))
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.Color(th.Accent))
	return model{
		th: th, input: in, spin: sp, artTint: th.Magenta, artCache: map[string][]string{},
		sixelCache: map[string]string{}, an: NewAnalyzer(), kar: NewKaraoke(),
		lyrSize: loadLyricSize(), bigCache: map[string]*bigBlock{}, vizStyle: loadVizStyle(),
		bars: make([]float64, numBands), peaks: make([]float64, numBands),
		s: styles{
			fg:     lipgloss.NewStyle().Foreground(lipgloss.Color(th.Fg)),
			muted:  lipgloss.NewStyle().Foreground(lipgloss.Color(th.Muted)),
			dim:    lipgloss.NewStyle().Foreground(lipgloss.Color(th.Dim)),
			accent: lipgloss.NewStyle().Foreground(lipgloss.Color(th.Accent)),
			sel:    lipgloss.NewStyle().Background(lipgloss.Color(th.Sel)),
			bold:   lipgloss.NewStyle().Foreground(lipgloss.Color(th.Fg)).Bold(true),
		},
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		b, auth, err := ensureEngine()
		return engineMsg{b, auth, err}
	})
}

// ---------- commands ----------

func (m model) call(fn string, args ...any) tea.Cmd {
	b := m.b
	return func() tea.Msg { return actionMsg{b.Call(nil, fn, args...)} }
}

func (m model) pollState() tea.Cmd {
	b := m.b
	return func() tea.Msg {
		var st State
		err := b.Call(&st, "state")
		return stateMsg{st, err}
	}
}

func tick() tea.Cmd {
	return tea.Tick(400*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m model) loadSection(i int) tea.Cmd {
	b, sec := m.b, sections[i]
	return func() tea.Msg {
		v := &view{title: sec.title, kind: sec.kind}
		var err error
		switch sec.kind {
		case "queue":
			err = b.Call(&v.items, "queue")
		case "search":
			return nil
		default:
			err = b.Call(&v.items, "lib", sec.kind)
		}
		return listMsg{v: v, err: err}
	}
}

func (m model) loadTracks(parent Item) tea.Cmd {
	b := m.b
	return func() tea.Msg {
		v := &view{title: parent.Name, kind: "tracks", parentType: parent.Type, parentID: parent.ID}
		err := b.Call(&v.items, "tracks", parent.Type, parent.ID)
		return listMsg{v: v, push: true, err: err}
	}
}

func (m model) search(term string) tea.Cmd {
	b := m.b
	return func() tea.Msg {
		v := &view{title: "Search · " + term, kind: "search"}
		err := b.Call(&v.items, "search", term)
		return listMsg{v: v, err: err}
	}
}

func loadArt(url string) tea.Cmd {
	return func() tea.Msg {
		img, _ := fetchImage(url)
		return artMsg{url, img}
	}
}

func (m model) loadLyrics(it Item) tea.Cmd {
	b := m.b
	return func() tea.Msg {
		lines, src := fetchLyrics(b, it)
		return lyricsMsg{it.ID, lines, src}
	}
}

func flashAfter() tea.Cmd {
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return flashMsg{} })
}

// ---------- update ----------

func (m model) cur() *view {
	if len(m.stack) == 0 {
		return nil
	}
	return m.stack[len(m.stack)-1]
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.artCache = map[string][]string{}
		m.bigCache = map[string]*bigBlock{}
		m.cellW, m.cellH, m.sixelOK = cellPixels()
		return m, nil

	case vizTickMsg:
		if !m.viz {
			return m, nil
		}
		m.stepBars()
		return m, vizTick()

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case engineMsg:
		if msg.err != nil {
			m.fatal = msg.err.Error()
			return m, nil
		}
		if !msg.auth {
			m.fatal = notSignedIn
			return m, nil
		}
		m.b, m.ready, m.loading = msg.b, true, true
		return m, tea.Batch(m.loadSection(0), m.pollState(), tick())

	case tickMsg:
		m.frame++
		if m.polling || m.b == nil {
			return m, tick()
		}
		m.polling = true
		return m, tea.Batch(m.pollState(), tick())

	case stateMsg:
		m.polling = false
		if msg.err != nil {
			m.flash = "engine: " + msg.err.Error()
			return m, nil
		}
		m.st = msg.st
		m.stAt = time.Now()
		var cmds []tea.Cmd
		if np := m.st.Np; np != nil {
			if np.Art != "" && np.Art != m.artURL {
				m.artURL = np.Art
				cmds = append(cmds, loadArt(np.Art))
			}
			if np.ID != "" && np.ID != m.lyricsCid {
				m.lyricsCid, m.lyrics, m.lyricsSrc = np.ID, nil, ""
				cmds = append(cmds, m.loadLyrics(*np))
			}
		}
		return m, tea.Batch(cmds...)

	case artMsg:
		if msg.url == m.artURL {
			m.artImg = msg.img
			m.artTint = vibrantColor(msg.img, m.th.Magenta)
			m.artCache = map[string][]string{}
		}
		return m, nil

	case lyricsMsg:
		if msg.key == m.lyricsCid {
			m.lyrics, m.lyricsSrc = msg.lines, msg.src
			if m.lyrics == nil {
				m.lyrics = []LyricLine{} // loaded, but the song has none
			}
		}
		return m, nil

	case listMsg:
		m.loading = false
		if msg.err != nil {
			m.flash = "error: " + msg.err.Error()
			return m, flashAfter()
		}
		if msg.push {
			m.stack = append(m.stack, msg.v)
		} else {
			m.stack = []*view{msg.v}
		}
		m.focus = 1
		return m, nil

	case actionMsg:
		if msg.err != nil {
			m.flash = "error: " + msg.err.Error()
			return m, tea.Batch(m.pollState(), flashAfter())
		}
		return m, m.pollState()

	case flashMsg:
		m.flash = ""
		return m, nil
	case cmdFlash:
		m.flash = string(msg)
		return m, flashAfter()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.cmdOpen {
		switch res, line := m.cmd.Key(k, m); res {
		case cmdline.Run:
			m.cmdOpen = false
			return m.runCommand(line)
		case cmdline.Closed:
			m.cmdOpen = false
		}
		return m, nil
	}
	if k.String() == ":" && !m.searching {
		if m.cmd == nil {
			m.cmd = cmdline.New(cmdHistoryPath())
		}
		m.showHelp = false
		m.cmdOpen = true
		m.cmd.Open("", m)
		return m, nil
	}
	if m.searching {
		switch k.String() {
		case "esc":
			m.searching = false
			m.input.Blur()
			return m, nil
		case "enter":
			term := strings.TrimSpace(m.input.Value())
			m.searching = false
			m.input.Blur()
			if term == "" {
				return m, nil
			}
			m.loading = true
			return m, m.search(term)
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(k)
		return m, cmd
	}

	key := k.String()
	if m.showHelp {
		// Any key closes the help; ctrl+c still quits.
		m.showHelp = false
		if key != "ctrl+c" {
			return m, nil
		}
	}
	if key == "?" {
		m.showHelp = true
		return m, nil
	}
	if m.viz {
		switch key {
		case "esc":
			return m.toggleViz()
		case "m":
			m.vizStyle = (m.vizStyle + 1) % len(vizStyles)
			saveVizStyle(m.vizStyle)
			return m, nil
		case "M":
			m.vizStyle = (m.vizStyle + len(vizStyles) - 1) % len(vizStyles)
			saveVizStyle(m.vizStyle)
			return m, nil
		case "x", "z":
			if key == "x" && m.lyrSize < len(lyricSizes)-1 {
				m.lyrSize++
			} else if key == "z" && m.lyrSize > 0 {
				m.lyrSize--
			}
			saveLyricSize(m.lyrSize)
			return m, nil
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			if i := int(key[0] - '1'); i < len(vizStyles) {
				m.vizStyle = i
				saveVizStyle(i)
			}
			return m, nil
		}
	}
	switch key {
	case "ctrl+c", "q":
		m.an.Stop()
		m.kar.Stop()
		// --keep leaves the engine playing; otherwise quitting stops the music.
		m.stopOnExit = !m.keep
		return m, tea.Quit
	case "Q":
		m.an.Stop()
		m.kar.Stop()
		m.stopOnExit = true
		return m, tea.Quit
	}
	if !m.ready {
		return m, nil
	}
	v := m.cur()

	switch key {
	case " ":
		return m, m.call("toggle")
	case "n", "]":
		return m, m.call("next")
	case "p", "[":
		return m, m.call("prev")
	case "right", "L":
		return m, m.call("seek", 10)
	case "left", "H":
		return m, m.call("seek", -10)
	case "+", "=":
		return m, m.call("vol", 0.05)
	case "-", "_":
		return m, m.call("vol", -0.05)
	case "s":
		return m, m.call("shuffle")
	case "r":
		return m, m.call("repeat")
	case "l":
		m.showLyr = !m.showLyr
		return m, nil
	case "v", "f":
		if audioUnavailable != "" {
			m.flash = "visualizer: " + audioUnavailable
			return m, flashAfter()
		}
		return m.toggleViz()
	case "K":
		if audioUnavailable != "" {
			m.flash = "karaoke: " + audioUnavailable
			return m, flashAfter()
		}
		return m.toggleKaraoke()
	case ",", "<":
		if m.kar.On() {
			m.kar.AddGain(-0.1)
			return m, nil
		}
	case ".", ">":
		if m.kar.On() {
			m.kar.AddGain(0.1)
			return m, nil
		}
	case "/":
		m.searching = true
		m.section = len(sections) - 1
		m.input.SetValue("")
		return m, m.input.Focus()
	case "tab":
		m.focus = 1 - m.focus
		return m, nil
	case "1", "2", "3", "4", "5", "6":
		i := int(key[0] - '1')
		return m.openSection(i)
	}

	if m.focus == 0 {
		switch key {
		case "j", "down":
			m.section = (m.section + 1) % len(sections)
		case "k", "up":
			m.section = (m.section + len(sections) - 1) % len(sections)
		case "enter", "right":
			return m.openSection(m.section)
		}
		return m, nil
	}

	if v == nil {
		return m, nil
	}
	n := len(v.items)
	page := m.listRows()
	switch key {
	case "j", "down":
		v.cursor++
	case "k", "up":
		v.cursor--
	case "ctrl+d", "pgdown":
		v.cursor += page / 2
	case "ctrl+u", "pgup":
		v.cursor -= page / 2
	case "g", "home":
		v.cursor = 0
	case "G", "end":
		v.cursor = n - 1
	case "esc", "backspace", "h":
		if len(m.stack) > 1 {
			m.stack = m.stack[:len(m.stack)-1]
		} else {
			m.focus = 0
		}
		return m, nil
	case "enter":
		if n == 0 {
			return m, nil
		}
		it := v.items[v.cursor]
		if it.isContainer() {
			m.loading = true
			return m, m.loadTracks(it)
		}
		return m, m.playFrom(v, v.cursor)
	case "P":
		if n > 0 && v.items[v.cursor].isContainer() {
			it := v.items[v.cursor]
			return m, m.call("playContainer", it.Type, it.ID, 0)
		}
	case "R":
		if v.kind == "queue" {
			return m.openSection(4)
		}
	}
	if v.cursor >= n {
		v.cursor = n - 1
	}
	if v.cursor < 0 {
		v.cursor = 0
	}
	return m, nil
}

func (m model) openSection(i int) (tea.Model, tea.Cmd) {
	m.section = i
	if sections[i].kind == "search" {
		m.searching = true
		m.input.SetValue("")
		return m, m.input.Focus()
	}
	m.loading = true
	return m, m.loadSection(i)
}

// playFrom queues what the user is looking at, starting at index i.
func (m model) playFrom(v *view, i int) tea.Cmd {
	switch {
	case v.parentType != "":
		return m.call("playContainer", v.parentType, v.parentID, i)
	case v.kind == "queue":
		return m.call("jump", i)
	}
	// A flat list of songs: queue a window of up to 300 songs from i.
	var ids []string
	start := 0
	for j, it := range v.items {
		if it.isContainer() {
			continue
		}
		if j == i {
			start = len(ids)
		}
		ids = append(ids, it.ID)
	}
	lo := start
	hi := lo + 300
	if hi > len(ids) {
		hi = len(ids)
	}
	return m.call("playSongs", ids[lo:hi], 0)
}

// ---------- layout ----------

const sidebarW = 27

func (m model) bodyH() int {
	// The body takes whatever is left after the header, the player and the
	// help line. It can be zero on a short window; View then drops it
	// instead of letting the frame grow past the last row.
	return max(0, m.h-1 /*header*/ -7 /*player*/ -1 /*help*/)
}

func (m model) rightW() int {
	if m.w < 118 {
		return 0
	}
	w := m.w * 36 / 100
	if w > 66 {
		w = 66
	}
	return w
}

func (m model) listRows() int { return max(0, m.bodyH()-4) }

func (m model) View() string {
	if m.w == 0 {
		return ""
	}
	if m.fatal != "" {
		box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.Red)).
			Padding(1, 3).Render(m.s.bold.Render("\U000F0388  Apple Music") + "\n\n" +
			lipgloss.NewStyle().Foreground(lipgloss.Color(m.th.Red)).Width(max(20, min(70, m.w-16))).Render(m.fatal) + "\n\n" + m.s.dim.Render("q to quit"))
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
	}
	if !m.ready {
		logo := m.gradient("  Apple Music", m.th.Accent, m.th.Magenta)
		box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.Muted)).
			Padding(1, 4).Render(logo + "\n\n" + m.spin.View() + m.s.dim.Render(" starting the playback engine…"))
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
	}

	if m.showHelp {
		return m.withCmdline(m.helpView())
	}
	if m.viz {
		return m.withCmdline(m.vizView())
	}
	header := m.header()
	bh := m.bodyH()
	rw := m.rightW()
	cw := m.w - sidebarW - rw

	side := m.panel(m.sidebar(sidebarW-4, bh-2), sidebarW, bh, m.focus == 0, "Library")
	var center string
	if m.showLyr && rw == 0 {
		center = m.panel(m.lyricsView(cw-4, bh-2), cw, bh, false, "Lyrics")
	} else {
		title := "Library"
		if v := m.cur(); v != nil {
			title = v.title
		}
		center = m.panel(m.listView(cw-4, bh-2), cw, bh, m.focus == 1, title)
	}
	// The frame is assembled to never grow past the last row: whatever the
	// window height, a frame taller than the terminal scrolls the alternate
	// screen and the top of the UI is pushed out of the window.
	parts := make([]string, 0, 4)
	if m.h >= 8 {
		parts = append(parts, header)
	}
	if bh >= 1 {
		body := lipgloss.JoinHorizontal(lipgloss.Top, side, center)
		if rw > 0 {
			body = lipgloss.JoinHorizontal(lipgloss.Top, body, m.panel(m.nowPanel(rw-4, bh-2), rw, bh, false, "Now Playing"))
		}
		parts = append(parts, body)
	}
	parts = append(parts, m.player())
	// The help line only when the whole frame still fits in the window.
	lines := 7 // the player
	if m.h >= 8 {
		lines++ // the header
	}
	if bh >= 1 {
		lines += bh // the body
	}
	if lines+1 <= m.h {
		parts = append(parts, m.help())
	}
	frame := lipgloss.JoinVertical(lipgloss.Left, parts...)
	if m.useSixel() && bh >= 3 {
		inner := rw - 4
		cols, rows, side := m.sixelArtDims(inner, m.artMaxRows(bh-2))
		x := sidebarW + cw + 2 + (inner-cols)/2
		frame = overlaySixel(frame, x, 2, rows, m.sixelFor(side))
	}
	return m.withCmdline(frame)
}

func (m model) withCmdline(frame string) string {
	if !m.cmdOpen || m.cmd == nil {
		return frame
	}
	return m.overlayCmdline(frame)
}

func (m model) panel(content string, w, h int, focused bool, title string) string {
	bc := m.th.Muted
	if focused {
		bc = m.th.Accent
	}
	border := lipgloss.RoundedBorder()
	st := lipgloss.NewStyle().Border(border).BorderForeground(lipgloss.Color(bc)).
		Width(w-2).Height(h-2).MaxHeight(h).Padding(0, 1)
	box := st.Render(content)
	// Splice the title into the top border.
	lines := strings.Split(box, "\n")
	if len(lines) > 0 && w > len(title)+6 {
		tc := m.th.Dim
		if focused {
			tc = m.th.Accent
		}
		t := lipgloss.NewStyle().Foreground(lipgloss.Color(bc)).Render(border.TopLeft+border.Top) +
			lipgloss.NewStyle().Foreground(lipgloss.Color(tc)).Bold(true).Render(" "+truncate(title, w-8)+" ")
		rest := w - lipgloss.Width(t) - 1
		if rest < 0 {
			rest = 0
		}
		lines[0] = t + lipgloss.NewStyle().Foreground(lipgloss.Color(bc)).Render(strings.Repeat(border.Top, rest)+border.TopRight)
	}
	return strings.Join(lines, "\n")
}

func (m model) header() string {
	logo := m.gradient("   Apple Music ", m.th.Accent, m.artTint)
	right := ""
	if m.loading {
		right = m.spin.View() + m.s.dim.Render(" loading ")
	}
	if m.flash != "" {
		right = lipgloss.NewStyle().Foreground(lipgloss.Color(m.th.Red)).Render(truncate(m.flash, m.w/2)) + " "
	}
	if m.kar.On() {
		right += lipgloss.NewStyle().Foreground(lipgloss.Color(m.th.Red)).Render(" \U000F036C karaoke ")
	}
	if m.st.Sf != "" {
		right += m.s.muted.Render(" \U000F02CB " + strings.ToUpper(m.st.Sf) + " ")
	}
	gap := m.w - lipgloss.Width(logo) - lipgloss.Width(right)
	if gap < 0 {
		gap = 0
	}
	return lipgloss.NewStyle().Bold(true).Render(logo) + strings.Repeat(" ", gap) + right
}

func (m model) sidebar(w, h int) string {
	var b strings.Builder
	for i, s := range sections {
		label := fmt.Sprintf(" %s  %s", s.icon, s.title)
		num := m.s.muted.Render(fmt.Sprintf("%d", i+1))
		line := padRight(label, w-2) + num
		switch {
		case i == m.section && m.focus == 0:
			line = lipgloss.NewStyle().Background(lipgloss.Color(m.th.Sel)).Foreground(lipgloss.Color(m.th.Accent)).Bold(true).
				Width(w).Render(padRight(label, w-2) + fmt.Sprintf("%d", i+1))
		case i == m.section:
			line = m.s.accent.Render(padRight(label, w-2)) + num
		default:
			line = m.s.fg.Render(padRight(label, w-2)) + num
		}
		b.WriteString(line + "\n")
	}
	if m.searching {
		b.WriteString("\n")
		m.input.Width = w - 4
		b.WriteString(m.input.View())
	}
	return b.String()
}

var eqFrames = []string{"▁▃▅", "▂▅▃", "▃▇▂", "▅▃▆", "▇▂▄", "▄▆▃", "▂▄▇", "▃▂▅"}

func (m model) isPlaying(it Item) bool {
	np := m.st.Np
	if np == nil {
		return false
	}
	return it.ID == np.ID || (it.Cid != "" && it.Cid == np.Cid)
}

func (m model) listView(w, h int) string {
	v := m.cur()
	if v == nil {
		return m.s.dim.Render("Pick a section on the left.")
	}
	if len(v.items) == 0 {
		if m.loading {
			return m.s.dim.Render("Loading…")
		}
		return m.s.dim.Render("Nothing here.")
	}
	rows := h - 2
	if v.cursor < v.offset {
		v.offset = v.cursor
	}
	if v.cursor >= v.offset+rows {
		v.offset = v.cursor - rows + 1
	}

	timeW, numW := 6, 4
	rest := w - numW - timeW - 2
	titleW, artistW, albumW := rest, 0, 0
	if rest > 60 {
		titleW = rest * 45 / 100
		artistW = rest * 27 / 100
		albumW = rest - titleW - artistW
	} else if rest > 30 {
		titleW = rest * 6 / 10
		artistW = rest - titleW
	}

	head := padRight("#", numW) + padRight("Title", titleW)
	if artistW > 0 {
		head += padRight("Artist", artistW)
	}
	if albumW > 0 {
		head += padRight("Album", albumW)
	}
	head += padLeft("\U000F0954", timeW)
	var b strings.Builder
	b.WriteString(m.s.muted.Bold(true).Render(head) + "\n")
	b.WriteString(m.s.muted.Render(strings.Repeat("─", w)) + "\n")

	for i := v.offset; i < len(v.items) && i < v.offset+rows; i++ {
		it := v.items[i]
		playing := m.isPlaying(it)
		num := fmt.Sprintf("%d", i+1)
		if playing {
			num = eqFrames[(m.frame/2)%len(eqFrames)]
			if m.sixelOK {
				// A static mark: an animated one would force the cover to redraw.
				num = "󰐊"
			}
			if m.st.St != stPlaying {
				num = "\U000F03E4"
			}
		}
		name := it.Name
		if it.isContainer() {
			icon := "\U000F0CB8 "
			if strings.HasSuffix(it.Type, "albums") {
				icon = "\U000F0025 "
			}
			name = icon + name
		}
		tm := ""
		if it.Dur > 0 {
			tm = fmtTime(float64(it.Dur))
		} else if it.Count > 0 {
			tm = fmt.Sprintf("%d", it.Count)
		}
		cells := []string{padRight(num, numW), padRight(truncate(name, titleW-1), titleW)}
		if artistW > 0 {
			cells = append(cells, padRight(truncate(it.Artist, artistW-1), artistW))
		}
		if albumW > 0 {
			cells = append(cells, padRight(truncate(it.Album, albumW-1), albumW))
		}
		cells = append(cells, padLeft(tm, timeW))
		line := strings.Join(cells, "")
		switch {
		case i == v.cursor && m.focus == 1:
			fg := m.th.Fg
			if playing {
				fg = m.artTint
			}
			line = lipgloss.NewStyle().Foreground(lipgloss.Color(m.th.Accent)).Background(lipgloss.Color(m.th.Sel)).Render("▌") +
				lipgloss.NewStyle().Background(lipgloss.Color(m.th.Sel)).Foreground(lipgloss.Color(fg)).Bold(true).Render(padRight(line, w-1))
		case playing:
			line = " " + lipgloss.NewStyle().Foreground(lipgloss.Color(m.artTint)).Bold(true).Render(line)
		default:
			line = " " + m.s.fg.Render(cells[0]+cells[1]) + m.s.dim.Render(strings.Join(cells[2:], ""))
		}
		b.WriteString(line + "\n")
	}
	if len(v.items) > rows {
		b.WriteString(m.s.muted.Render(fmt.Sprintf("  %d / %d", v.cursor+1, len(v.items))))
	}
	return b.String()
}

func (m model) nowPanel(w, h int) string {
	np := m.st.Np
	if np == nil {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.s.dim.Render("\U000F0388\n\nNothing playing"))
	}
	cols := w
	rows := cols / 2
	maxRows := m.artMaxRows(h)
	if rows > maxRows {
		rows = maxRows
		cols = rows * 2
	}
	var parts []string
	art := m.art(cols, rows)
	if m.useSixel() {
		// Reserve blank cells; View draws the real picture over them.
		_, r, _ := m.sixelArtDims(w, maxRows)
		for i := 0; i < r; i++ {
			parts = append(parts, strings.Repeat(" ", w))
		}
	} else if art != nil {
		pad := (w - cols) / 2
		for _, l := range art {
			parts = append(parts, strings.Repeat(" ", pad)+l)
		}
	} else {
		parts = append(parts, lipgloss.Place(w, rows, lipgloss.Center, lipgloss.Center, m.s.muted.Render("\U000F0025")))
	}
	parts = append(parts, "",
		lipgloss.PlaceHorizontal(w, lipgloss.Center, lipgloss.NewStyle().Foreground(lipgloss.Color(m.artTint)).Bold(true).Render(truncate(np.Name, w))),
		lipgloss.PlaceHorizontal(w, lipgloss.Center, m.s.fg.Render(truncate(np.Artist, w))),
		lipgloss.PlaceHorizontal(w, lipgloss.Center, m.s.dim.Render(truncate(np.Album, w))),
		"")
	used := len(parts)
	if h-used > 3 {
		parts = append(parts, m.lyricsView(w, h-used))
	}
	return strings.Join(parts, "\n")
}

func (m model) art(cols, rows int) []string {
	if m.artImg == nil {
		return nil
	}
	key := fmt.Sprintf("%dx%d", cols, rows)
	if l, ok := m.artCache[key]; ok {
		return l
	}
	l := renderArt(m.artImg, cols, rows)
	m.artCache[key] = l
	return l
}

func (m model) lyricsView(w, h int) string {
	if m.st.Np == nil {
		return ""
	}
	if len(m.lyrics) == 0 {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.s.muted.Render("\U000F0388  no lyrics"))
	}
	synced := m.lyrics[0].At >= 0
	cur := -1
	if synced {
		for i, l := range m.lyrics {
			if l.At <= m.now()+0.25 {
				cur = i
			}
		}
	}
	start := 0
	if cur > h/2 {
		start = cur - h/2
	}
	var out []string
	for i := start; i < len(m.lyrics) && len(out) < h; i++ {
		text := truncate(m.lyrics[i].Text, w)
		if text == "" {
			text = "♪"
		}
		var st lipgloss.Style
		switch {
		case !synced:
			st = m.s.fg
		case i == cur:
			st = lipgloss.NewStyle().Foreground(lipgloss.Color(m.artTint)).Bold(true)
		case i < cur:
			st = m.s.muted
		default:
			st = m.s.dim
		}
		out = append(out, lipgloss.PlaceHorizontal(w, lipgloss.Center, st.Render(text)))
	}
	return strings.Join(out, "\n")
}

func (m model) player() string {
	w := m.w
	inner := w - 4
	np := m.st.Np
	artCols := 0
	var art []string
	if m.rightW() == 0 && np != nil {
		artCols = 10
		art = m.art(artCols, 5)
		if art == nil {
			artCols = 0
		}
	}
	tw := inner
	if artCols > 0 {
		tw = inner - artCols - 2
	}
	if tw < 8 {
		artCols, art, tw = 0, nil, inner // no room for both: keep the text
	}

	title, sub := m.s.dim.Render("Nothing playing. Press enter on a song"), ""
	if np != nil {
		title = lipgloss.NewStyle().Foreground(lipgloss.Color(m.artTint)).Bold(true).Render(truncate(np.Name, tw-12))
		sub = m.s.fg.Render(truncate(np.Artist, tw/2)) + m.s.muted.Render("  ·  ") + m.s.dim.Render(truncate(np.Album, tw/2-6))
		sub = truncate(sub, tw)
	}
	stateIcon := ""
	switch m.st.St {
	case stPlaying:
		stateIcon = m.s.accent.Render(eqFrames[(m.frame/2)%len(eqFrames)])
	case stLoading, stWaiting:
		stateIcon = m.spin.View()
	}
	line1 := truncate(title+"  "+stateIcon, tw)

	// progress
	tl, tr := fmtTime(m.now()), fmtTime(m.st.Dur)
	barW := tw - lipgloss.Width(tl) - lipgloss.Width(tr) - 2
	line3 := m.s.dim.Render(tl) + " " + m.progress(barW) + " " + m.s.dim.Render(tr)
	line3 = truncate(line3, tw)

	// controls
	play := "\U000F040A"
	if m.st.St == stPlaying {
		play = "\U000F03E4"
	}
	ctl := m.s.fg.Render("\U000F04AE  ") + lipgloss.NewStyle().Foreground(lipgloss.Color(m.artTint)).Bold(true).Render(play) + m.s.fg.Render("  \U000F04AD")
	shuf := m.s.muted.Render("\U000F049E")
	if m.st.Shuffle != 0 {
		shuf = m.s.accent.Render("\U000F049D")
	}
	rep := m.s.muted.Render("\U000F0457")
	switch m.st.Repeat {
	case 1:
		rep = m.s.accent.Render("\U000F0458")
	case 2:
		rep = m.s.accent.Render("\U000F0456")
	}
	vol := m.volume(12)
	q := ""
	if m.st.Len > 0 {
		q = m.s.muted.Render(fmt.Sprintf("  \U000F0411 %d/%d", m.st.Pos+1, m.st.Len))
	}
	line4 := ctl + "     " + shuf + "  " + rep + "     " + vol + q
	if lipgloss.Width(line4) > tw {
		line4 = ctl + "     " + shuf + "  " + rep + "     " + vol // drop the queue count
	}
	line4 = truncate(line4, tw)

	textBlock := strings.Join([]string{line1, sub, line3, line4, ""}, "\n")
	content := textBlock
	if artCols > 0 {
		content = lipgloss.JoinHorizontal(lipgloss.Top, strings.Join(art, "\n"), "  ", textBlock)
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.Muted)).
		Width(w-2).Height(5).Padding(0, 1).Render(content)
}

func (m model) progress(w int) string {
	if w < 4 {
		return ""
	}
	frac := 0.0
	if m.st.Dur > 0 {
		frac = math.Min(1, m.now()/m.st.Dur)
	}
	filled := int(frac * float64(w-1))
	a, _ := colorful.Hex(m.th.Accent)
	b, _ := colorful.Hex(m.artTint)
	var sb strings.Builder
	for i := 0; i < w; i++ {
		switch {
		case i < filled:
			c := a.BlendLab(b, float64(i)/float64(w)).Clamped().Hex()
			sb.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render("━"))
		case i == filled:
			sb.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(m.th.Fg)).Render("●"))
		default:
			sb.WriteString(m.s.muted.Render("─"))
		}
	}
	return sb.String()
}

func (m model) volume(w int) string {
	n := int(math.Round(m.st.Vol * float64(w)))
	icon := "\U000F057E"
	if m.st.Vol == 0 {
		icon = "\U000F075F"
	}
	return m.s.fg.Render(icon+" ") + m.s.accent.Render(strings.Repeat("▰", n)) + m.s.muted.Render(strings.Repeat("▱", w-n)) +
		m.s.dim.Render(fmt.Sprintf(" %d%%", int(math.Round(m.st.Vol*100))))
}

func (m model) help() string {
	keys := [][2]string{{"space", "play"}, {"n/p", "next/prev"}, {"←/→", "seek"}, {"+/-", "vol"}, {"s", "shuffle"},
		{"r", "repeat"}, {"/", "search"}, {"l", "lyrics"}, {"K", "karaoke"}, {"P", "play all"}, {"tab", "focus"}, {"?", "all keys"}, {"q", "quit"}}
	if m.keep {
		keys = append(keys[:len(keys)-1], [2]string{"q", "quit (keeps playing)"}, [2]string{"Q", "quit+stop"})
	}
	var parts []string
	for _, k := range keys {
		parts = append(parts, m.s.accent.Render(k[0])+" "+m.s.dim.Render(k[1]))
	}
	return truncate(" "+strings.Join(parts, m.s.muted.Render(" · ")), m.w)
}

func (m model) gradient(s, from, to string) string {
	a, _ := colorful.Hex(from)
	b, _ := colorful.Hex(to)
	r := []rune(s)
	var sb strings.Builder
	for i, ch := range r {
		t := 0.0
		if len(r) > 1 {
			t = float64(i) / float64(len(r)-1)
		}
		sb.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(a.BlendLab(b, t).Clamped().Hex())).Bold(true).Render(string(ch)))
	}
	return sb.String()
}

// ---------- text helpers ----------

func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return visual(s)
	}
	// Cut in logical order first; visual() then puts the ellipsis on the
	// correct side for right-to-left text.
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return visual(string(r) + "…")
}

func padRight(s string, w int) string {
	d := w - lipgloss.Width(s)
	if d <= 0 {
		return s
	}
	return s + strings.Repeat(" ", d)
}

func padLeft(s string, w int) string {
	d := w - lipgloss.Width(s)
	if d <= 0 {
		return s
	}
	return strings.Repeat(" ", d) + s
}
