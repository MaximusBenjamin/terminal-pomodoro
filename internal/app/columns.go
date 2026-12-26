package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// holdColumns makes what follows a name stand in its column, however wide the
// terminal draws the name. Terminals do not agree on characters made of several
// code points (Devanagari "न्दी" is 1 cell here and 2 in tmux). One cell too many
// pushed the right border off the screen, the line wrapped, and the whole tab
// was garbled, for everyone who had such a name on their board.
//
// After such a character the cursor is told its column before the next piece
// that does not continue the text: a bar, a number, a border. The line is
// cleared first, so that nothing old shows where the terminal drew less. view
// must start at the left edge of the screen.
func holdColumns(view string) string {
	lines := strings.Split(view, "\n")
	for i, line := range lines {
		var out strings.Builder
		var state byte
		col, held := 0, false
		unsure, spaced := false, false
		for rest := line; rest != ""; {
			seq, w, n, next := ansi.DecodeSequence(rest, state, nil)
			rest, state = rest[n:], next
			r, size := utf8.DecodeRuneInString(seq)
			if unsure && spaced && w > 0 && r != ' ' && !unicode.IsLetter(r) {
				out.WriteString(ansi.CursorHorizontalAbsolute(col + 1))
				unsure, held = false, true
			}
			out.WriteString(seq)
			col += w
			if w > 0 {
				spaced = r == ' '
			}
			if !unicode.IsControl(r) && (len(seq) > size || w == 0) {
				unsure = true
			}
		}
		if held {
			lines[i] = ansi.EraseEntireLine + out.String()
		}
	}
	return strings.Join(lines, "\n")
}
