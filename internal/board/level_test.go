package board

import "testing"

func TestLevels(t *testing.T) {
	for _, c := range []struct {
		h     float64
		n     int
		title string
	}{{0, 1, "Novice"}, {4.9, 1, "Novice"}, {5, 2, "Novice"}, {50, 5, "Apprentice"}, {225, 10, "Scholar"}, {950, 20, "Master"}, {2175, 30, "Legend"}} {
		if n, title := levelFor(c.h); n != c.n || title != c.title {
			t.Errorf("levelFor(%v) = %d %s, want %d %s", c.h, n, title, c.n, c.title)
		}
	}
}
