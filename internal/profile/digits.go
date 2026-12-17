package profile

import (
	"strings"
	"unicode/utf8"
)

// pixels are the digits and units of hours ("573h", "10.4h", "45m") on a
// grid five pixels high ('#' on). bigText draws a pixel as a half block,
// one cell wide and half a line high, which is about square, so the digits
// keep the proportions of ordinary numbers.
var pixels = map[rune][5]string{
	'0': {"###", "#.#", "#.#", "#.#", "###"},
	'1': {".#.", "##.", ".#.", ".#.", "###"},
	'2': {"###", "..#", "###", "#..", "###"},
	'3': {"###", "..#", "###", "..#", "###"},
	'4': {"#.#", "#.#", "###", "..#", "..#"},
	'5': {"###", "#..", "###", "..#", "###"},
	'6': {"###", "#..", "###", "#.#", "###"},
	'7': {"###", "..#", "..#", "..#", "..#"},
	'8': {"###", "#.#", "###", "#.#", "###"},
	'9': {"###", "#.#", "###", "..#", "###"},
	'.': {".", ".", ".", ".", "#"},
	'h': {"#..", "#..", "###", "#.#", "#.#"},
	'm': {".....", "####.", "#.#.#", "#.#.#", "#.#.#"},
}

// bigText is s in large digits three lines high, a pixel apart, or false
// when s has a character there is no glyph for.
func bigText(s string) ([3]string, bool) {
	var px [5]string
	for i, r := range s {
		g, ok := pixels[r]
		if !ok {
			return [3]string{}, false
		}
		for j := range px {
			if i > 0 {
				px[j] += "."
			}
			px[j] += g[j]
		}
	}
	var rows [3]string
	for j := range rows {
		var b strings.Builder
		for k := range px[0] {
			top := px[2*j][k] == '#'
			bot := 2*j+1 < len(px) && px[2*j+1][k] == '#'
			switch {
			case top && bot:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bot:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		rows[j] = b.String()
	}
	return rows, true
}

// bigWidth is how wide bigText(s) is, or 0 when it cannot be drawn.
func bigWidth(s string) int {
	rows, ok := bigText(s)
	if !ok {
		return 0
	}
	return utf8.RuneCountInString(rows[0])
}
