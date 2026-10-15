package ui

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// Wrap breaks s into lines of at most w cells.
func Wrap(s string, w int) []string {
	var out []string
	for _, para := range strings.Split(strings.TrimSpace(s), "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			for runewidth.StringWidth(word) > w {
				cut := runewidth.Truncate(word, w, "")
				if line != "" {
					out = append(out, line)
					line = ""
				}
				out = append(out, cut)
				word = word[len(cut):]
			}
			switch {
			case line == "":
				line = word
			case runewidth.StringWidth(line)+1+runewidth.StringWidth(word) <= w:
				line += " " + word
			default:
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out
}
