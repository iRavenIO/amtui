# amtui

Apple Music in the terminal, the same on macOS (Apple silicon and Intel) and
Linux (arm64 and amd64). One self-contained binary per platform, no cgo; on
Linux it is built for Omarchy (Hyprland + foot).

The music plays in Apple's own web player (music.apple.com), which handles the
DRM, inside a hidden Chrome for Testing. amtui drives it over the Chrome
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

## Install

| System | Command |
|---|---|
| macOS, or Linux with Homebrew | `brew tap koushamad/tap https://gitlab.com/koushamad/homebrew-tap` then `brew install amtui` |
| Arch, Omarchy, Manjaro | `yay -S amtui-bin` |
| Debian, Ubuntu, Mint | add the apt repository, then `sudo apt install amtui` |
| Fedora, RHEL, openSUSE | add the rpm repository, then `sudo dnf install amtui` (or `zypper`) |
| Alpine | add the apk repository, then `apk add amtui` |
| Any Mac or Linux | `curl -fsSL https://koushamad.gitlab.io/packages/install.sh \| sh -s amtui` |
| Go 1.27+ | `go install gitlab.com/koushamad/amtui@latest` |

Adding the apt, rpm or apk repository is one copy and paste each, on
https://koushamad.gitlab.io/packages. Every release is also on the
[releases page](https://gitlab.com/koushamad/amtui/-/releases) as plain
archives for macOS and Linux (amd64 and arm64) with checksums.

## First run

```sh
amtui
```

The first start does everything that is needed, once:

1. It downloads the playback engine from Google into amtui's own folder,
   about 170 MB: Chrome for Testing, which carries the Widevine module that
   decrypts Apple Music. It cannot be bundled into amtui, but it needs no
   installer and no `sudo`.
2. On Linux it checks that the system has the libraries Chrome needs and, if
   some are missing, offers to install them with apt, dnf, zypper or pacman
   (`AMTUI_YES=1` answers yes, for scripts). macOS needs nothing.
3. If you are not signed in yet, it opens Apple Music in a window; sign in and
   the window closes by itself. `amtui login` does the same at any time.

`amtui setup --update` fetches a newer engine later.

Files live in `~/Library/Application Support/amtui` on macOS and
`~/.local/share/applemusic-tui` on Linux.

## Requirements

- An Apple Music subscription.
- Linux: the usual desktop libraries Chrome needs (NSS, GTK 3, ALSA and so
  on). A desktop has them, the deb and rpm packages pull them in, and amtui
  offers to install any that are missing. Chrome is built against glibc, so
  musl systems such as Alpine can install amtui but cannot play.
- Linux: PipeWire (`pw-record`, `pw-loopback`, `wpctl`) for the visualizer and
  karaoke. macOS cannot capture what the speakers play without a virtual audio
  device, so there the visualizer and karaoke are off and amtui says so.
- Cover art uses Sixel where the terminal has it (foot, iTerm2, WezTerm) and
  half blocks elsewhere. `AMTUI_SIXEL=1` forces Sixel, `AMTUI_SIXEL=0` turns
  it off.

## Build from source

Go 1.27+:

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
amtui login      sign in to Apple Music once (the window closes by itself)
amtui setup      get the playback engine now (--update: newer versions)
amtui toggle     play/pause        amtui next | prev
amtui status     one-line "now playing" (for Waybar or a status bar)
amtui stop       stop playback (Linux: and shut the engine down)
amtui search QUERY        songs, albums and playlists, one per line with a TYPE:ID
amtui play QUERY          play the best match (--song, --album, --playlist)
amtui play --id TYPE:ID   play exactly one result of amtui search
amtui play | amtui pause  resume, or pause
```

The commands use the engine that is already running, so the open player
shows what they do; scripts and assistants can drive the music this way.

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
| `:` | a command, with a menu as you type: `:play blue train`, `:vol 50`, `:seek 1:20`, `:go albums`, `:open NAME` |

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
