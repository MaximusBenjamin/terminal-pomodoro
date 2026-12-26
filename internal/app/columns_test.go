package app

import (
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// drawn puts line on a screen that gives every code point its own width, as
// many terminals do, and returns the column each │ lands in.
func drawn(line string) []int {
	var at []int
	var state byte
	p := ansi.NewParser()
	for col := 0; line != ""; {
		seq, _, n, next := ansi.DecodeSequence(line, state, p)
		line, state = line[n:], next
		if strings.HasPrefix(seq, "\x1b[") {
			if to, err := strconv.Atoi(strings.TrimSuffix(seq[2:], "G")); err == nil {
				col = to - 1
			}
			continue
		}
		if seq == "│" {
			at = append(at, col)
		}
		for _, r := range seq {
			if !unicode.In(r, unicode.M, unicode.Cf) {
				col += ansi.StringWidth(string(r))
			}
		}
	}
	return at
}

func TestAnyNameLeavesTheBordersInPlace(t *testing.T) {
	st := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Padding(0, 1).Width(40)
	apart := 0
	for _, name := range []string{"Ann", "हिन्दी नाम", "प्रत्येक विद्यार्थी", "Zoë", "Zoe\u0308", "น้ำ", "👨‍👩‍👧 home", "🇳🇱", "李明", "\u200bx"} {
		view := st.Render("1. " + name + strings.Repeat(" ", 20-lipgloss.Width(name)) + "━━━ 12.4h")
		held := holdColumns(view)
		if ansi.Strip(held) != ansi.Strip(view) || lipgloss.Width(held) != lipgloss.Width(view) {
			t.Errorf("%q: the text changed:\n%q\n%q", name, view, held)
		}
		want := "0 41"
		at := func(v string) string {
			cols := drawn(strings.Split(v, "\n")[1])
			return strconv.Itoa(cols[0]) + " " + strconv.Itoa(cols[1])
		}
		if got := at(held); got != want {
			t.Errorf("%q: borders in columns %s, want %s", name, got, want)
		}
		if at(view) != want {
			apart++
		}
		if name == "Ann" && held != view {
			t.Errorf("a plain line was changed: %q", held)
		}
	}
	if apart < 2 {
		t.Errorf("only %d of the names are drawn wider than counted: this tests nothing", apart)
	}
}
