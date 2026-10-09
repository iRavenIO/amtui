package main

import "testing"

func TestKindOf(t *testing.T) {
	for typ, want := range map[string]string{
		"songs": "song", "library-songs": "song", "albums": "album",
		"library-playlists": "playlist", "stations": "stations",
	} {
		if got := kindOf(Item{Type: typ}); got != want {
			t.Errorf("%s: got %s, want %s", typ, got, want)
		}
	}
	if d := describe(Item{Name: "Kum Gibi", Artist: "Ahmet Kaya"}); d != "Kum Gibi - Ahmet Kaya" {
		t.Errorf("describe: %q", d)
	}
}
