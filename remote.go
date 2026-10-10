package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// Remote commands for scripts and agents: search, play, pause. They use the
// engine that is already running (the one the open player shows), and start
// it hidden only when there is none.

// remoteEngine connects to the running engine, starting it if needed.
func remoteEngine() (Player, error) {
	b, auth, err := ensureEngine()
	if err != nil {
		return nil, err
	}
	if !auth {
		b.Close()
		return nil, errors.New("not signed in; run: amtui login")
	}
	return b, nil
}

func kindOf(it Item) string {
	switch it.Type {
	case "songs", "library-songs":
		return "song"
	case "albums", "library-albums":
		return "album"
	case "playlists", "library-playlists":
		return "playlist"
	}
	return it.Type
}

// searchCmd is "amtui search QUERY": one result per line, the ref first so
// "amtui play --id REF" can play exactly that one.
func searchCmd(args []string) error {
	term := strings.TrimSpace(strings.Join(args, " "))
	if term == "" {
		return errors.New("usage: amtui search QUERY")
	}
	b, err := remoteEngine()
	if err != nil {
		return err
	}
	defer b.Close()
	var items []Item
	if err := b.Call(&items, "search", term); err != nil {
		return err
	}
	if len(items) == 0 {
		fmt.Println("nothing found")
		return nil
	}
	for _, it := range items {
		line := fmt.Sprintf("%s:%s\t%s\t%s", it.Type, it.ID, kindOf(it), it.Name)
		if it.Artist != "" {
			line += " - " + it.Artist
		}
		fmt.Println(line)
	}
	return nil
}

// playCmd is "amtui play [--song|--album|--playlist] QUERY",
// "amtui play --id TYPE:ID", or "amtui play" to resume.
func playCmd(args []string) error {
	want, ref := "", ""
	var words []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--song" || a == "--album" || a == "--playlist":
			want = strings.TrimPrefix(a, "--")
		case a == "--id" && i+1 < len(args):
			ref = args[i+1]
			i++
		default:
			words = append(words, a)
		}
	}
	term := strings.TrimSpace(strings.Join(words, " "))
	b, err := remoteEngine()
	if err != nil {
		return err
	}
	defer b.Close()

	if ref == "" && term == "" { // resume
		var st State
		if err := b.Call(&st, "state"); err != nil {
			return err
		}
		if st.St != stPlaying {
			return b.Call(nil, "toggle")
		}
		return nil
	}
	if ref != "" {
		typ, id, ok := strings.Cut(ref, ":")
		if !ok {
			return errors.New("--id takes TYPE:ID, as amtui search prints it")
		}
		if kindOf(Item{Type: typ}) == "song" {
			return b.Call(nil, "playSongs", []string{id}, 0)
		}
		return b.Call(nil, "playContainer", typ, id, 0)
	}

	said, err := playSearch(b, want, term)
	if err != nil {
		return err
	}
	fmt.Println(said)
	return nil
}

// playSearch plays what a search finds first (of the kind wanted, or
// any): an album or playlist whole; a song with the other songs found
// after it, so the music goes on. It says what plays.
func playSearch(b Player, want, term string) (string, error) {
	var items []Item
	if err := b.Call(&items, "search", term); err != nil {
		return "", err
	}
	var picked []Item
	for _, it := range items {
		if want == "" || kindOf(it) == want {
			picked = append(picked, it)
		}
	}
	if len(picked) == 0 {
		return "", fmt.Errorf("nothing found for %q", term)
	}
	first := picked[0]
	if kindOf(first) != "song" {
		if err := b.Call(nil, "playContainer", first.Type, first.ID, 0); err != nil {
			return "", err
		}
		return fmt.Sprintf("playing %s %s", kindOf(first), describe(first)), nil
	}
	var ids []string
	for _, it := range picked {
		if kindOf(it) == "song" {
			ids = append(ids, it.ID)
		}
	}
	if err := b.Call(nil, "playSongs", ids, 0); err != nil {
		return "", err
	}
	return fmt.Sprintf("playing %s, then %d more songs found for %q", describe(first), len(ids)-1, term), nil
}

func describe(it Item) string {
	if it.Artist != "" {
		return it.Name + " - " + it.Artist
	}
	return it.Name
}

// pauseCmd is "amtui pause": pauses if playing, and does nothing otherwise.
func pauseCmd() error {
	b := statusPlayer()
	if b == nil {
		return nil // no engine: nothing plays
	}
	defer b.Close()
	var st State
	if err := b.Call(&st, "state"); err != nil {
		return err
	}
	if st.St == stPlaying {
		return b.Call(nil, "toggle")
	}
	return nil
}

func runRemote(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "amtui:", err)
		os.Exit(1)
	}
}
