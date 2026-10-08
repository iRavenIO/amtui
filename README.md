# amtui

Apple Music in the terminal. One self-contained binary per platform, no cgo:
macOS (arm64, amd64) and Linux (arm64, amd64). On Linux it is built for
Omarchy (Hyprland + foot).

- **macOS:** the Music app plays the music and amtui controls it through
  `osascript`. No browser is involved.
- **Linux:** the music plays in a headless Chromium running music.apple.com,
  so Apple's own web player handles the DRM. amtui drives it over the Chrome
  DevTools Protocol (bound to 127.0.0.1) and draws the player with Bubble Tea.

## Features

- Library, playlists, albums, songs, up next and catalog search
- Cover art (Sixel on foot, half blocks elsewhere) and a colour taken from it
- Synced lyrics from Apple Music, with LRCLIB as a fallback
- Persian and other right-to-left text shaped and laid out correctly
- Full-screen visualizer driven by what the speakers actually play
- Big lyrics in the visualizer, readable from across the room
- Karaoke: your mic goes to the speakers, over the music, with low latency
- Follows the current Omarchy theme (a built-in palette elsewhere)
- `amtui status` for Waybar

## Requirements

Both platforms need an Apple Music subscription.

### macOS

- The binary, and the Music app signed in to Apple Music. Nothing else.
- The first run makes macOS ask whether your terminal may control Music
  (Automation). Allow it. If you said no, switch it on under System Settings >
  Privacy & Security > Automation (the entry is for your terminal app, with
  "Music" below it).
- Library, playlists, albums, songs, up next, search, lyrics and cover art all
  work. Search also covers Apple's catalog through the public iTunes Search API,
  but a catalog result can only be opened in Music (it is not queued by amtui).
- Cover art is drawn with Sixel in iTerm2 and WezTerm; other terminals get half
  blocks. Set `AMTUI_SIXEL=1` to force Sixel, `AMTUI_SIXEL=0` to turn it off.
- The visualizer and karaoke are Linux only: macOS cannot capture what the
  speakers play without a virtual audio device. amtui says so instead of
  pretending.
- Lyrics come from the song's lyrics in Music when it has them, with synced
  lyrics from LRCLIB when available.
- Playing a list of songs goes through a playlist named "amtui queue" that
  amtui recreates each time (at most 100 songs).

### Linux

- Chromium with Widevine, as `chromium` in `PATH`, and the Widevine CDM in the
  profile at `~/.local/share/applemusic-tui/chromium/WidevineCdm`. amtui checks
  both and tells you which one is missing. Chromium and Widevine cannot be
  bundled, so install them yourself.
- PipeWire (`pw-record`, `pw-loopback`, `wpctl`) for the visualizer and karaoke.
- Sixel cover art on foot.

## Build and install

Go 1.27+. From source:

```sh
make build
install -m755 amtui ~/.local/bin/amtui
```

`make dist` writes `dist/amtui-{darwin,linux}-{arm64,amd64}`, all static
(`CGO_ENABLED=0`). Copy the one for your machine somewhere on `PATH`. A binary
downloaded on a Mac may need `xattr -d com.apple.quarantine amtui`.

## Usage

```
amtui            open the player (q or closing the window stops the music)
amtui --keep     same, but q leaves the music playing (Q still stops it)
amtui login      sign in to Apple Music (Linux, once; on macOS sign in in the Music app)
amtui toggle     play/pause        amtui next | prev
amtui status     one-line "now playing" (for Waybar or a status bar)
amtui stop       stop playback (Linux: and shut the engine down)
```

Press `?` in the player for every key. The main ones:

| Key | Action |
|---|---|
| `space` | play / pause |
| `n` `p` | next / previous |
| `←` `→` | seek 10s |
| `+` `-` | volume |
| `/` | search |
| `l` | lyrics panel |
| `v` | full-screen visualizer and lyrics (Linux) |
| `x` `z` | bigger / smaller lyrics (visualizer) |
| `K` | karaoke on / off (Linux) |
| `,` `.` | karaoke voice volume |

Use headphones for karaoke, or the mic will pick up the speakers.

## Tests

```sh
go test ./...                                   # or: make test
make vet                                        # go vet for all four targets
KARAOKE_LIVE=1 go test -run KaraokeLive ./...   # needs PipeWire
ENGINE_LIVE=1 go test -run LyricsLive ./...     # needs the running engine
```

## License

MIT, see [LICENSE](LICENSE).
