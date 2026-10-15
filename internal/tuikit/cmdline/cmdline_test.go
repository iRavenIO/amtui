package cmdline

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"gitlab.com/koushamad/amtui/internal/tuikit/ui"
)

type fruits struct{}

func (fruits) Suggest(l *Line) ([]Suggestion, int) {
	word, from, _, fields := l.Word()
	if len(fields) == 0 || len(fields) == 1 && word != "" {
		return Match([]Suggestion{{Insert: "eat", Label: "eat"}, {Insert: "drop", Label: "drop"}}, word), from
	}
	return Match([]Suggestion{{Insert: `"green apple"`, Label: "green apple", ID: "a1"}, {Insert: "banana", Label: "banana", ID: "b1"}}, strings.Trim(word, `"`)), from
}

func (fruits) Hint(text string) string {
	if strings.HasPrefix(text, "eat") {
		return "eat FRUIT"
	}
	return ""
}

func typeText(l *Line, s string) {
	for _, r := range s {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		if r == ' ' {
			k = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		}
		l.Key(k, fruits{})
	}
}

func TestLine(t *testing.T) {
	hist := filepath.Join(t.TempDir(), "history")
	l := New(hist)
	l.Open("", fruits{})
	typeText(l, "e")
	if len(l.Menu) != 1 || l.Menu[0].Label != "eat" {
		t.Fatalf("menu: %+v", l.Menu)
	}
	l.Key(tea.KeyMsg{Type: tea.KeyTab}, fruits{})
	if l.Text != "eat " || l.Hint() != "eat FRUIT" || len(l.Menu) != 2 {
		t.Fatalf("after tab: %q %q %+v", l.Text, l.Hint(), l.Menu)
	}
	l.Key(tea.KeyMsg{Type: tea.KeyDown}, fruits{})
	l.Key(tea.KeyMsg{Type: tea.KeyEnter}, fruits{})
	if l.Text != `eat "green apple" ` || l.Picked["green apple"] != "a1" {
		t.Fatalf("taken: %q %v", l.Text, l.Picked)
	}
	res, line := l.Key(tea.KeyMsg{Type: tea.KeyEnter}, fruits{})
	if res != Run || line != `eat "green apple"` {
		t.Fatalf("run: %v %q", res, line)
	}
	if args, err := SplitArgs(line); err != nil || len(args) != 2 || args[1] != "green apple" {
		t.Fatalf("split: %q %v", args, err)
	}
	// The history survives a new line.
	l = New(hist)
	l.Open("", fruits{})
	l.Key(tea.KeyMsg{Type: tea.KeyUp}, fruits{})
	if l.Text != `eat "green apple"` {
		t.Fatalf("history: %q", l.Text)
	}
	l.Key(tea.KeyMsg{Type: tea.KeyCtrlU}, fruits{})
	if res, _ := l.Key(tea.KeyMsg{Type: tea.KeyBackspace}, fruits{}); res != Closed {
		t.Fatal("backspace on an empty line closes it")
	}
	cv := ui.NewCanvas(40, 10)
	l.Open("ea", fruits{})
	l.Draw(cv, "#333333", "#555555")
	if s := cv.Plain(); !strings.Contains(s, ":ea") || !strings.Contains(s, "eat") {
		t.Fatalf("drawn:\n%s", s)
	}
}
