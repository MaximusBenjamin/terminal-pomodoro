package profile

import (
	"strings"
	"unicode/utf8"
)

// glyphs draws hours ("573h", "10.4h", "45m") three lines high in half
// blocks, so the number that matters most is the largest thing on the page.
var glyphs = map[rune][3]string{
	'0': {"█▀█", "█ █", "▀▀▀"},
	'1': {"▄█ ", " █ ", "▀▀▀"},
	'2': {"▀▀█", "█▀▀", "▀▀▀"},
	'3': {"▀▀█", "▀▀█", "▀▀▀"},
	'4': {"█ █", "▀▀█", "  ▀"},
	'5': {"█▀▀", "▀▀█", "▀▀▀"},
	'6': {"█▀▀", "█▀█", "▀▀▀"},
	'7': {"▀▀█", "  █", "  ▀"},
	'8': {"█▀█", "█▀█", "▀▀▀"},
	'9': {"█▀█", "▀▀█", "▀▀▀"},
	'.': {" ", " ", "▀"},
	'h': {"█  ", "█▀█", "▀ ▀"},
	'm': {"     ", "█▀█▀▄", "▀ ▀ ▀"},
}

// bigText is s in large digits, a column apart, each column of a glyph
// drawn scale times, or false when s has a character there is no glyph for.
func bigText(s string, scale int) ([3]string, bool) {
	var rows [3]string
	for i, r := range s {
		g, ok := glyphs[r]
		if !ok {
			return [3]string{}, false
		}
		for j := range rows {
			if i > 0 {
				rows[j] += " "
			}
			for _, c := range g[j] {
				rows[j] += strings.Repeat(string(c), scale)
			}
		}
	}
	return rows, true
}

// bigWidth is how wide bigText(s, scale) is, or 0 when it cannot be drawn.
func bigWidth(s string, scale int) int {
	rows, ok := bigText(s, scale)
	if !ok {
		return 0
	}
	return utf8.RuneCountInString(rows[0])
}
