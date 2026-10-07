package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// The iTunes Search API (itunes.apple.com/search, public, no key) is how the
// Music app backend searches Apple's whole catalog, not just the library.

type itunesResult struct {
	WrapperType       string `json:"wrapperType"`
	TrackID           int64  `json:"trackId"`
	CollectionID      int64  `json:"collectionId"`
	TrackName         string `json:"trackName"`
	CollectionName    string `json:"collectionName"`
	ArtistName        string `json:"artistName"`
	TrackTimeMillis   int    `json:"trackTimeMillis"`
	TrackCount        int    `json:"trackCount"`
	TrackViewURL      string `json:"trackViewUrl"`
	CollectionViewURL string `json:"collectionViewUrl"`
	ArtworkURL100     string `json:"artworkUrl100"`
}

const catalogTag = "cat:"

func parseITunes(data []byte) ([]itunesResult, error) {
	var r struct {
		Results []itunesResult `json:"results"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return r.Results, nil
}

// itunesItem turns a result into a list row plus the page to open for it.
// Catalog ids start with "cat:" so they never collide with library ids.
func itunesItem(r itunesResult) (it Item, page string, ok bool) {
	switch {
	case r.WrapperType == "track" && r.TrackID != 0:
		return Item{ID: fmt.Sprintf("%s%d", catalogTag, r.TrackID), Type: "songs", Name: r.TrackName,
			Artist: r.ArtistName, Album: r.CollectionName, Dur: r.TrackTimeMillis / 1000}, r.TrackViewURL, true
	case r.WrapperType == "collection" && r.CollectionID != 0:
		return Item{ID: fmt.Sprintf("%s%d", catalogTag, r.CollectionID), Type: "albums", Name: r.CollectionName,
			Artist: r.ArtistName, Count: r.TrackCount}, r.CollectionViewURL, true
	}
	return Item{}, "", false
}

// musicURL rewrites an https Apple Music link to the music:// scheme, which
// macOS hands to the Music app instead of the browser.
func musicURL(u string) string {
	for _, p := range []string{"https://", "http://"} {
		if strings.HasPrefix(u, p) {
			return "music://" + strings.TrimPrefix(u, p)
		}
	}
	return u
}

var itunesClient = &http.Client{Timeout: 8 * time.Second}

// itunesGet queries base+path (search or lookup) with the given parameters.
func itunesGet(base, path string, q url.Values) ([]itunesResult, error) {
	if c := os.Getenv("AMTUI_STOREFRONT"); c != "" {
		q.Set("country", c)
	}
	resp, err := itunesClient.Get(base + path + "?" + q.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("iTunes Search answered %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return parseITunes(data)
}
