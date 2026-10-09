package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

const usage = `amtui: Apple Music in the terminal

  amtui            open the player (q or closing the window stops the music)
  amtui --keep     same, but q leaves the music playing (Q still stops it)
  amtui login      sign in to Apple Music once (opens a window that closes itself)
  amtui setup      get the playback engine now (done by itself on the first run);
                   amtui setup --update fetches newer versions
  amtui toggle     play/pause        amtui next | prev
  amtui status     one-line "now playing" (for Waybar)
  amtui stop       stop playback and shut the engine down
  amtui --version  print the version
`

// version is set at build time: -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "", "--keep", "-k":
		keep := cmd != ""
		if !keep {
			// Closing the terminal window sends SIGHUP: stop the music too.
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, syscall.SIGHUP, syscall.SIGTERM)
			go func() {
				<-sig
				stopEngine()
				os.Exit(0)
			}()
		}
		// The first run downloads the engine; do it here, where the
		// progress shows, rather than behind the player's splash screen.
		if _, err := setupEngine(false, printProgress); err != nil {
			fail(err)
		}
		// Likewise the first sign-in: open the window instead of a player
		// that can only say "not signed in".
		if !signedIn() {
			fmt.Println("amtui: not signed in to Apple Music yet")
			if !signIn() {
				fail(errors.New("not signed in: the sign-in window was closed"))
			}
		}
		if os.Getenv("AMTUI_SIXEL") == "" && probeSixel() {
			os.Setenv("AMTUI_SIXEL", "1")
		}
		m := newModel()
		m.keep = keep
		p := tea.NewProgram(m, tea.WithAltScreen())
		final, err := p.Run()
		if err != nil {
			// A closed terminal can also surface here as a read error.
			if !keep {
				stopEngine()
			}
			fail(err)
		}
		if fm, ok := final.(model); ok && fm.stopOnExit {
			stopEngine()
		}
	case "login":
		login()
	case "stop":
		stopEngine()
	case "toggle", "next", "prev":
		b, auth, err := ensureEngine()
		if err != nil {
			fail(err)
		}
		if !auth {
			fail(fmt.Errorf("not signed in; run: amtui login"))
		}
		if err := b.Call(nil, cmd); err != nil {
			fail(err)
		}
	case "status":
		b := statusPlayer()
		if b == nil {
			return
		}
		defer b.Close()
		var st State
		if b.Call(&st, "state") == nil && st.Np != nil {
			icon := "\U000F03E4"
			if st.St == stPlaying {
				icon = "\U000F040A"
			}
			fmt.Printf("%s %s - %s\n", icon, st.Np.Name, st.Np.Artist)
		}
	case "-h", "--help", "help":
		fmt.Print(usage)
	case "setup":
		st, err := setupEngine(len(os.Args) > 2 && os.Args[2] == "--update", printProgress)
		if err != nil {
			fail(err)
		}
		fmt.Printf("playback engine ready: Chrome for Testing %s, Widevine %s\n", st.ChromeVersion, st.Widevine)
	case "doctor": // hidden: test the playback engine in a scratch folder
		if err := doctor(); err != nil {
			fail(err)
		}
	case "-v", "--version", "version":
		fmt.Println("amtui", version)
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "amtui:", err)
	os.Exit(1)
}
