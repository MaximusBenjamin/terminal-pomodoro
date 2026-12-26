package common

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// B39: whatever the heights, the run holds the cursor, fits together with its
// "more" lines, and no longer run (or as long and more centred) does.
func TestB39VisibleItems(t *testing.T) {
	seed := rand.Int63()
	r := rand.New(rand.NewSource(seed))
	for i := 0; i < 20000; i++ {
		heights := make([]int, 1+r.Intn(20))
		for j := range heights {
			heights[j] = 1 + r.Intn(4)
		}
		cursor, room := r.Intn(len(heights)), r.Intn(30)-3
		fits := func(a, b int) bool {
			need := 0
			for _, h := range heights[a : b+1] {
				need += h
			}
			if a > 0 {
				need++
			}
			if b < len(heights)-1 {
				need++
			}
			return need <= room
		}
		off := func(a, b int) int { return max(cursor-a-(b-cursor), (b-cursor)-(cursor-a)) }
		first, last := VisibleItems(heights, cursor, room)
		bad := first < 0 || first > cursor || last < cursor || last >= len(heights) ||
			!fits(first, last) && first != last
		for a := 0; a <= cursor; a++ {
			for b := cursor; b < len(heights); b++ {
				longer := b-a > last-first || b-a == last-first && off(a, b) < off(first, last)
				bad = bad || fits(a, b) && longer
			}
		}
		if bad {
			t.Fatalf("seed %d: heights %v, cursor %d, room %d: items %d to %d", seed, heights, cursor, room, first, last)
		}
	}
}

// B39: a list that fits comes out as written; one that does not loses blank
// lines first, then items, and everything under it stays.
func TestB39FitList(t *testing.T) {
	head := func() []string { return []string{"Title", ""} }
	foot := func() []string { return []string{"", "field", "", "keys"} }
	items := []string{"a", "b", "c", "d", "e", "f"}
	for room, want := range map[int]string{
		12: "Title||a|b|c|d|e|f||field||keys",
		11: "Title|a|b|c|d|e|f||field||keys",
		9:  "Title|a|b|c|d|e|f|field|keys",
		8:  "Title|a|b|c|d|  ↓ 2 more|field|keys",
		6:  "Title|  ↑ 2 more|c|  ↓ 3 more|field|keys",
	} {
		got := strings.Join(strings.Split(FitList(head(), items, 2, foot(), 38, room-2), "\n"), "|")
		if got != want {
			t.Errorf("room %d:\n got %q\nwant %q", room, got, want)
		}
	}
}

// B39: with any lines that wrap, the screen is no taller than its room, and
// holds the item at the cursor and all under the list, whenever those fit.
func TestB39FitListKeepsWhatMatters(t *testing.T) {
	seed := rand.Int63()
	r := rand.New(rand.NewSource(seed))
	line := func(tag string) string { return tag + strings.Repeat(" word", r.Intn(12)) }
	const width = 30
	height := func(lines ...string) int {
		return lipgloss.Height(lipgloss.NewStyle().Width(width).Render(strings.Join(lines, "\n")))
	}
	for i := 0; i < 3000; i++ {
		items := make([]string, 1+r.Intn(30))
		for j := range items {
			items[j] = line(fmt.Sprintf("item%d.", j))
		}
		cursor, room := r.Intn(len(items)), r.Intn(30)
		foot := []string{"", line("field"), "", line("keys"), ""}[:4+r.Intn(2)]
		need := height("Title", items[cursor], foot[1], foot[3]) + 2
		got := FitList([]string{"Title", ""}, items, cursor, slices.Clone(foot), width-2, room-2)
		if need <= room && (height(got) > room || !strings.Contains(got, items[cursor]) ||
			!strings.Contains(got, foot[1]) || !strings.Contains(got, foot[3])) {
			t.Fatalf("seed %d, case %d: room %d, cursor %d:\n%s", seed, i, room, cursor, got)
		}
	}
}

// T5: VisibleItems answers as it did when it tried every start and end.
func TestVisibleItemsAsBefore(t *testing.T) {
	before := func(heights []int, cursor, room int) (first, last int) {
		first, last = cursor, cursor
		offCentre := func(from, to int) int { return max(from+to-2*cursor, 2*cursor-from-to) }
		for from := 0; from <= cursor; from++ {
			used := min(from, 1)
			for to := from; to < len(heights); to++ {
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
	seed := rand.Int63()
	r := rand.New(rand.NewSource(seed))
	for i := 0; i < 10000; i++ {
		heights := make([]int, 1+r.Intn(200))
		for j := range heights {
			heights[j] = 1 + r.Intn(5)
		}
		cursor, room := r.Intn(len(heights)), r.Intn(60)-5
		a, b := before(heights, cursor, room)
		if first, last := VisibleItems(heights, cursor, room); first != a || last != b {
			t.Fatalf("seed %d, case %d: cursor %d, room %d: %d to %d, was %d to %d", seed, i, cursor, room, first, last, a, b)
		}
	}
}
