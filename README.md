# amtui

Apple Music in the terminal, built for Omarchy (Hyprland + foot).

The music plays in a headless Chromium running music.apple.com, so Apple's own
web player handles the DRM. amtui drives it over the Chrome DevTools Protocol
(bound to 127.0.0.1) and draws the player with Bubble Tea.

## Features

- Library, playlists, albums, songs, up next and catalog search
- Cover art (Sixel on foot, half blocks elsewhere) and a colour taken from it
- Synced lyrics from Apple Music, with LRCLIB as a fallback
- Persian and other right-to-left text shaped and laid out correctly
- Full-screen visualizer driven by what the speakers actually play
- Big lyrics in the visualizer, readable from across the room
- Karaoke: your mic goes to the speakers, over the music, with low latency
- Follows the current Omarchy theme
- `amtui status` for Waybar

## Requirements

- Go 1.27+
- Chromium with Widevine in `~/.local/share/applemusic-tui/chromium`
- PipeWire (`pw-record`, `pw-loopback`, `wpctl`) for the visualizer and karaoke
- An Apple Music subscription

## Build

```sh
go build -o amtui .
install -m755 amtui ~/.local/bin/amtui
```

## Usage

```
amtui            open the player (q or closing the window stops the music)
amtui --keep     same, but q leaves the music playing (Q still stops it)
amtui login      sign in to Apple Music (once)
amtui toggle     play/pause        amtui next | prev
amtui status     one-line "now playing" (for Waybar)
amtui stop       stop playback and shut the engine down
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
| `v` | full-screen visualizer and lyrics |
| `x` `z` | bigger / smaller lyrics (visualizer) |
| `K` | karaoke on / off |
| `,` `.` | karaoke voice volume |

Use headphones for karaoke, or the mic will pick up the speakers.

## Tests

```sh
go test ./...
KARAOKE_LIVE=1 go test -run KaraokeLive ./...   # needs PipeWire
ENGINE_LIVE=1 go test -run LyricsLive ./...     # needs the running engine
```
