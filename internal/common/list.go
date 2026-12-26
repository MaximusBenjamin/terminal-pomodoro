package common

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// VisibleItems picks the items of a list to show in room lines: the longest
// run around the cursor, as centred on it as can be, that fits together with a
// line for those hidden above and one for those hidden below. heights holds
// the lines each item takes. The item at the cursor is always shown, also when
// it does not fit.
func VisibleItems(heights []int, cursor, room int) (first, last int) {
	first, last = cursor, cursor
	offCentre := func(from, to int) int { return max(from+to-2*cursor, 2*cursor-from-to) }
	// Every item takes a line, so a run that starts further up cannot fit.
	for from := max(0, cursor-room); from <= cursor; from++ {
		used := min(from, 1) // the line for those above
		for to := from; to < len(heights) && used <= room; to++ {
			used += heights[to]
			need := used
			if to < len(heights)-1 {
				need++
			}
			longer := to-from > last-first ||
				to-from == last-first && offCentre(from, to) < offCentre(first, last)
			if to >= cursor && need <= room && longer {
				first, last = from, to
			}
		}
	}
	return first, last
}

// FitList lays out head, the list, and foot for a tab of the given size, 0
// wide when it has none yet. When it does not all fit, blank lines go first,
// then the items furthest from the cursor.
func FitList(head, items []string, cursor int, foot []string, width, height int) string {
	if width == 0 {
		return strings.Join(slices.Concat(head, items, foot), "\n")
	}
	// The panel wraps 2 columns wider and holds 2 lines more than the size a
	// tab is given. A line longer than that wraps and counts as two or more.
	wrap, room := lipgloss.NewStyle().Width(width+2), height+2
	count := func(lines ...string) (n int) {
		for _, l := range lines {
			n += lipgloss.Height(wrap.Render(l))
		}
		return n
	}
	heights := make([]int, len(items))
	list := 0
	for i, it := range items {
		heights[i] = count(it)
		list += heights[i]
	}
	for count(head...)+list+count(foot...) > room {
		if n := len(foot); n > 0 && foot[n-1] == "" {
			foot = foot[:n-1] // an empty last line shows nothing: it goes first
		} else if i := slices.Index(head, ""); i >= 0 {
			head = slices.Delete(head, i, i+1)
		} else if i := slices.Index(foot, ""); i >= 0 {
			foot = slices.Delete(foot, i, i+1)
		} else {
			break
		}
	}
	if left := room - count(head...) - count(foot...); list > left && len(items) > 0 {
		first, last := VisibleItems(heights, cursor, left)
		shown := items[first : last+1]
		if first > 0 {
			shown = slices.Concat([]string{MutedStyle.Render(fmt.Sprintf("  ↑ %d more", first))}, shown)
		}
		if below := len(items) - 1 - last; below > 0 {
			shown = slices.Concat(shown, []string{MutedStyle.Render(fmt.Sprintf("  ↓ %d more", below))})
		}
		items = shown
	}
	return strings.Join(slices.Concat(head, items, foot), "\n")
}
