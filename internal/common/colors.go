package common

import "strings"

// SubjectColors are the colours subjects get: the first six as they have
// always been, then six more. The iPhone app has its own list.
var SubjectColors = []string{
	"#ff9e64", "#bb9af7", "#9ece6a", "#e0af68", "#7dcfff", "#f7768e",
	"#5b6ee1", "#8c9440", "#d7ff5f", "#41a6b5", "#c2447e", "#ad5fff",
}

// NextColor is the colour for a new subject when the active subjects have the
// colours in used: the first one nobody has, ignoring case. When all are
// taken it is the least used one, the earliest of those on a tie.
func NextColor(used []string) string {
	count := make([]int, len(SubjectColors))
	for _, u := range used {
		for i, c := range SubjectColors {
			if strings.EqualFold(u, c) {
				count[i]++
			}
		}
	}
	best := 0
	for i, n := range count {
		if n < count[best] {
			best = i
		}
	}
	return SubjectColors[best]
}
