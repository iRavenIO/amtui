package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

const usage = `amtui: Apple Music in the terminal

  amtui            open the player (q or closing the window stops the music)
  amtui --keep     same, but q leaves the music playing (Q still stops it)
  amtui login      open a window to sign in to Apple Music (once)
  amtui toggle     play/pause        amtui next | prev
  amtui status     one-line "now playing" (for Waybar)
  amtui stop       stop playback and shut the engine down
`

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
		if !browserUp() {
			return
		}
		b, err := connect()
		if err != nil {
			return
		}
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
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
}

func login() {
	if browserUp() {
		closeBrowser()
	}
	fmt.Println("Opening Apple Music. Sign in, then close the window.")
	cmd, err := startBrowser(false)
	if err != nil {
		fail(err)
	}
	cmd.Wait()
	fmt.Println("Done. Run: amtui")
}

// stopEngine stops playback and shuts the hidden browser down.
func stopEngine() {
	if !browserUp() {
		return
	}
	if b, err := connect(); err == nil {
		b.Call(nil, "stop")
		b.Close()
	}
	closeBrowser()
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "amtui:", err)
	os.Exit(1)
}
