package main

import (
	"errors"
)

// Player is the playback engine behind the UI. The UI only ever talks to it
// through Call, with these function names:
//
//	state                  -> State
//	lib kind               -> []Item   (recent, playlists, albums, songs)
//	queue                  -> []Item   (what plays after the current song)
//	tracks type id         -> []Item
//	search term            -> []Item
//	playContainer type id start, playSongs ids start, jump i
//	toggle, next, prev, seek seconds, vol delta, shuffle, repeat, stop
//
// On Linux it is a Chromium running music.apple.com (backend_linux.go); on
// macOS it is the Music app, driven through osascript (musicapp.go).
type Player interface {
	Call(out any, fn string, args ...any) error
	Close()
}

// lyricsSource is implemented by players that have the song words locally
// (the Music app). The web player fetches Apple's lyrics through "lyrics".
type lyricsSource interface {
	TrackLyrics(it Item) string
}

// notice is an error that is really a message for the user, shown as is.
type notice string

func (n notice) Error() string { return string(n) }

func flashText(err error) string {
	var n notice
	if errors.As(err, &n) {
		return n.Error()
	}
	return "error: " + err.Error()
}
