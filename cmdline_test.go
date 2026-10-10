package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type fakePlayer struct{ calls []string }

func (f *fakePlayer) Call(out any, fn string, args ...any) error {
	parts := []string{fn}
	for _, x := range args {
		if v, ok := x.(float64); ok {
			parts = append(parts, strconv.FormatFloat(v, 'f', -1, 64))
			continue
		}
		parts = append(parts, fmt.Sprint(x))
	}
	f.calls = append(f.calls, strings.Join(parts, " "))
	return nil
}
func (f *fakePlayer) Close() {}

func cmdKeys(m tea.Model, ks ...string) tea.Model {
	for _, k := range ks {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		if cmd != nil {
			if out := cmd(); out != nil {
				if _, isFlash := out.(flashMsg); !isFlash {
					m, _ = m.Update(out)
				}
			}
		}
	}
	return m
}

func typeCmd(m tea.Model, s string) tea.Model {
	for _, r := range s {
		m = cmdKeys(m, string(r))
	}
	return m
}

func TestCommandLine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fp := &fakePlayer{}
	m := newModel()
	m.b, m.ready, m.w, m.h = fp, true, 120, 36
	m.st.Vol, m.st.T = 0.8, 50
	m.stack = []*view{{title: "Albums", kind: "albums", items: []Item{{Type: "albums", ID: "a1", Name: "Blue Train", Artist: "John Coltrane"}}}}
	m.focus = 1
	var tm tea.Model = m
	tm = cmdKeys(tm, ":")
	if !tm.(model).cmdOpen || !strings.Contains(tm.View(), "a command: play") {
		t.Fatalf("the line should open with its hint:\n%s", tm.View())
	}
	tm = typeCmd(tm, "vo")
	if mm := tm.(model); len(mm.cmd.Menu) != 1 || mm.cmd.Menu[0].Label != "vol" {
		t.Fatalf("menu: %+v", mm.cmd.Menu)
	}
	tm = cmdKeys(tm, "tab")
	tm = typeCmd(tm, "50")
	tm = cmdKeys(tm, "enter")
	if len(fp.calls) == 0 || !strings.HasPrefix(fp.calls[len(fp.calls)-1], "vol -0.3") {
		t.Fatalf("calls: %v", fp.calls)
	}
	tm = cmdKeys(tm, ":")
	tm = typeCmd(tm, "seek 1:20")
	tm = cmdKeys(tm, "enter")
	if !strings.HasPrefix(fp.calls[len(fp.calls)-1], "seek 30") {
		t.Fatalf("calls: %v", fp.calls)
	}
	tm = cmdKeys(tm, ":")
	tm = typeCmd(tm, "play blue")
	if mm := tm.(model); len(mm.cmd.Menu) != 1 || mm.cmd.Menu[0].Label != "Blue Train" {
		t.Fatalf("play menu: %+v", mm.cmd.Menu)
	}
	tm = cmdKeys(tm, "tab", "enter")
	if !strings.HasPrefix(fp.calls[len(fp.calls)-1], "playContainer albums a1") {
		t.Fatalf("calls: %v", fp.calls)
	}
	tm = cmdKeys(tm, ":")
	tm = typeCmd(tm, "nope")
	tm = cmdKeys(tm, "enter")
	if !strings.Contains(tm.(model).flash, "no command") {
		t.Fatalf("flash %q", tm.(model).flash)
	}
}
