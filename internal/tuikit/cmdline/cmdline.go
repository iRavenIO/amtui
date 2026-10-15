// Package cmdline is the tools' command line, as in vim: ":" and a
// command, a menu over it that offers what fits the word being typed
// (filtered as it is typed; tab or the arrows choose, enter takes), a hint
// of what the command takes, the line editing keys of a shell (ctrl-a, -e,
// -u, -w ...), and a history kept across runs. What fits where is the
// tool's: it answers through a Provider.
package cmdline

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"
	"gitlab.com/koushamad/amtui/internal/tuikit/fsx"
	"gitlab.com/koushamad/amtui/internal/tuikit/ui"
)

// Suggestion is one line of the menu.
type Suggestion struct {
	Insert string // what goes into the line
	Label  string // what the menu shows
	Detail string // after it, faint
	Color  string // a ● in this colour first
	ID     string // what the inserted name stands for (an event's ID)
}

// Provider is the tool's side: what the word at the cursor could be (and
// where that word starts), and a short hint of what a command takes.
type Provider interface {
	Suggest(l *Line) ([]Suggestion, int)
	Hint(text string) string
}

// Line is the command line's state.
type Line struct {
	Text   string
	Cursor int // in runes

	Menu []Suggestion
	From int // where the word being typed starts (runes)
	Sel  int // the chosen suggestion, -1 for none

	// Picked are names taken from the menu, with what they stand for, so a
	// name in the line means the very thing chosen.
	Picked map[string]string

	history []string
	hpos    int // len(history) when not browsing
	path    string
	hint    string
}

// Result is what a key did.
type Result int

const (
	Editing Result = iota // the line is still open
	Run                   // enter on a command: run it
	Closed                // esc, or backspace on an empty line
)

// New is a line whose history is kept in historyPath ("" keeps none).
func New(historyPath string) *Line {
	l := &Line{path: historyPath, Sel: -1}
	l.history = loadHistory(historyPath)
	return l
}

// Open starts the line with text (":goto " for a key that means it).
func (c *Line) Open(text string, p Provider) {
	c.Text, c.Cursor = text, len([]rune(text))
	c.hpos = len(c.history)
	c.Picked = map[string]string{}
	c.refresh(p)
}

// Hint is the line under the prompt (what the command takes, or the menu's
// several matches).
func (c *Line) Hint() string { return c.hint }

func loadHistory(path string) []string {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var h []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			h = append(h, l)
		}
	}
	return h[max(0, len(h)-500):]
}

func (c *Line) remember(line string) {
	if n := len(c.history); n > 0 && c.history[n-1] == line {
		return
	}
	c.history = append(c.history, line)
	if c.path != "" {
		_ = fsx.WriteFileAtomic(c.path, []byte(strings.Join(c.history[max(0, len(c.history)-500):], "\n")+"\n"), 0o600)
	}
}

// Key handles a key. On Run, line is the command, already in the history.
func (c *Line) Key(k tea.KeyMsg, p Provider) (res Result, line string) {
	r := []rune(c.Text)
	browsing := c.Text == "" || c.hpos < len(c.history)
	switch k.String() {
	case "esc", "ctrl+c":
		if c.Sel >= 0 {
			c.Sel = -1
			return Editing, ""
		}
		return Closed, ""
	case "enter":
		if c.Sel >= 0 && c.Sel < len(c.Menu) {
			c.Accept(c.Menu[c.Sel], p)
			return Editing, ""
		}
		line = strings.TrimSpace(c.Text)
		if line == "" {
			return Closed, ""
		}
		c.remember(line)
		return Run, line
	case "tab", "ctrl+n":
		if len(c.Menu) == 1 {
			c.Accept(c.Menu[0], p)
		} else if len(c.Menu) > 1 {
			c.Sel = (c.Sel + 1) % len(c.Menu)
		}
		return Editing, ""
	case "shift+tab", "ctrl+p":
		if len(c.Menu) > 0 {
			c.Sel = (c.Sel - 1 + len(c.Menu)) % len(c.Menu)
		}
		return Editing, ""
	case "down":
		if !browsing && len(c.Menu) > 0 {
			c.Sel = (c.Sel + 1) % len(c.Menu)
			return Editing, ""
		}
		if c.hpos < len(c.history) {
			c.hpos++
			c.Text = ""
			if c.hpos < len(c.history) {
				c.Text = c.history[c.hpos]
			}
			c.Cursor = len([]rune(c.Text))
		}
	case "up":
		if !browsing && len(c.Menu) > 0 {
			c.Sel = (c.Sel - 1 + len(c.Menu)) % len(c.Menu)
			return Editing, ""
		}
		if c.hpos > 0 {
			c.hpos--
			c.Text = c.history[c.hpos]
			c.Cursor = len([]rune(c.Text))
		}
	case "backspace", "ctrl+h":
		if c.Cursor > 0 {
			c.Text = string(append(r[:c.Cursor-1], r[c.Cursor:]...))
			c.Cursor--
		} else if len(r) == 0 {
			return Closed, "" // as in vim, backspace on an empty line leaves
		}
	case "delete", "ctrl+d":
		if c.Cursor < len(r) {
			c.Text = string(append(r[:c.Cursor], r[c.Cursor+1:]...))
		}
	case "left", "ctrl+b":
		c.Cursor = max(0, c.Cursor-1)
	case "right", "ctrl+f":
		c.Cursor = min(len(r), c.Cursor+1)
	case "home", "ctrl+a":
		c.Cursor = 0
	case "end", "ctrl+e":
		c.Cursor = len(r)
	case "ctrl+u":
		c.Text, c.Cursor = string(r[c.Cursor:]), 0
	case "ctrl+w":
		i := c.Cursor
		for i > 0 && r[i-1] == ' ' {
			i--
		}
		for i > 0 && r[i-1] != ' ' {
			i--
		}
		c.Text, c.Cursor = string(append(r[:i], r[c.Cursor:]...)), i
	default:
		if k.Type != tea.KeyRunes && k.Type != tea.KeySpace {
			return Editing, ""
		}
		ins := k.Runes
		if k.Type == tea.KeySpace {
			ins = []rune{' '}
		}
		c.Text = string(r[:c.Cursor]) + string(ins) + string(r[c.Cursor:])
		c.Cursor += len(ins)
		c.hpos = len(c.history)
	}
	c.refresh(p)
	return Editing, ""
}

// Accept puts a suggestion into the line in place of the word typed.
func (c *Line) Accept(sg Suggestion, p Provider) {
	r := []rune(c.Text)
	rest := strings.TrimLeft(string(r[c.Cursor:]), " ")
	c.Text = string(r[:c.From]) + sg.Insert + " " + rest
	c.Cursor = c.From + len([]rune(sg.Insert)) + 1
	if sg.ID != "" {
		c.Picked[strings.Trim(sg.Insert, `"`)] = sg.ID
	}
	c.refresh(p)
}

func (c *Line) refresh(p Provider) {
	c.Menu, c.From = p.Suggest(c)
	c.Sel = -1
	c.hint = p.Hint(c.Text)
}

// Before is the text before the cursor.
func (c *Line) Before() string { return string([]rune(c.Text)[:c.Cursor]) }

// Match keeps the suggestions whose insert starts with q (any case).
func Match(opts []Suggestion, q string) []Suggestion {
	var out []Suggestion
	for _, o := range opts {
		if strings.HasPrefix(strings.ToLower(o.Insert), strings.ToLower(q)) {
			out = append(out, o)
		}
	}
	return out
}

// Word is the word being typed (and where it starts), the one before it,
// and the fields before the cursor.
func (c *Line) Word() (word string, from int, prev string, fields []string) {
	before := c.Before()
	fields = strings.Fields(before)
	typing := !strings.HasSuffix(before, " ") && len(fields) > 0
	if typing {
		word = fields[len(fields)-1]
	}
	from = c.Cursor - len([]rune(word))
	if n := len(fields); typing && n >= 2 {
		prev = fields[n-2]
	} else if !typing && n > 0 {
		prev = fields[n-1]
	}
	return word, from, prev, fields
}

// SplitArgs splits a command line like a shell: spaces separate, quotes
// ("..." or '...') keep spaces, a backslash escapes.
func SplitArgs(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	quote, has, esc := rune(0), false, false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'':
			esc = true
			has = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, has = r, true
		case r == ' ' || r == '\t':
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if quote != 0 {
		return nil, errors.New("a quote is not closed")
	}
	if has {
		out = append(out, cur.String())
	}
	return out, nil
}

// Draw puts the line on the last row of cv: ":" and the text, what the
// command takes above it, and above that the suggestions for the word
// being typed. popBg and selBg are the theme's box and selection colours.
func (c *Line) Draw(cv *ui.Canvas, popBg, selBg string) {
	y := cv.H - 1
	bg := popBg
	cv.Fill(0, y, cv.W, 1, ui.Style{})
	hint := c.hint
	top := y
	if hint != "" {
		top--
		cv.Fill(0, top, cv.W, 1, ui.Style{BG: bg})
		cv.Text(1, top, hint, ui.Style{Faint: true, BG: bg}, cv.W-2)
	}
	if n := len(c.Menu); n > 0 {
		rows := min(n, 8, max(1, top-3))
		first := 0
		if c.Sel >= rows {
			first = c.Sel - rows + 1
		}
		mw := 0
		for _, sg := range c.Menu {
			w := runewidth.StringWidth(sg.Label) + 2
			if sg.Color != "" {
				w += 2
			}
			if sg.Detail != "" {
				w += runewidth.StringWidth(sg.Detail) + 3
			}
			mw = max(mw, w)
		}
		mw = min(max(mw, 24), cv.W-2)
		mx := min(1+c.From, cv.W-mw)
		for k := 0; k < rows; k++ {
			idx := first + k
			sg := c.Menu[idx]
			ly := top - rows + k
			st := ui.Style{BG: bg}
			if idx == c.Sel {
				st = ui.Style{BG: selBg, Bold: true}
			}
			cv.Fill(mx, ly, mw, 1, st)
			x := mx + 1
			if sg.Color != "" {
				cv.Set(x, ly, '●', ui.Style{FG: sg.Color, BG: st.BG})
				x += 2
			}
			n := cv.Text(x, ly, sg.Label, st, mw-(x-mx)-1)
			if sg.Detail != "" {
				cv.Text(x+n+2, ly, sg.Detail, ui.Style{Faint: true, BG: st.BG}, mw-(x-mx)-n-3)
			}
		}
		if n > rows {
			cv.TextRight(mx, top-rows-1, mw, fmt.Sprintf(" %d of %d ", min(n, first+rows), n), ui.Style{Faint: true, BG: bg})
		}
	}
	cv.Set(0, y, ':', ui.Style{Bold: true})
	r := []rune(c.Text)
	start := max(0, c.Cursor-(cv.W-3))
	cv.Text(1, y, string(r[start:]), ui.Style{}, cv.W-2)
	cx := 1 + runewidth.StringWidth(string(r[start:c.Cursor]))
	ch := ' '
	if c.Cursor < len(r) {
		ch = r[c.Cursor]
	}
	cv.Set(min(cx, cv.W-1), y, ch, ui.Style{BG: "#C7C7CC", FG: "#000000"})
}
