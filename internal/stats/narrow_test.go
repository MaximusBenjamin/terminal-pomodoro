package stats

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestNarrowList(t *testing.T) {
	ss, habits := sampleData()
	out := plain(statsOf(73, 18, ss, habits).View())
	if !inOrder(out, "Today", "All time", "Streak", "This week", "maths", "physics") || strings.Contains(out, "latin") {
		t.Errorf("the list:\n%s", out)
	}
	if out := plain(statsOf(114, 7, ss, habits).View()); !strings.Contains(out, "All time") || strings.Contains(out, "j/k move") {
		t.Errorf("a low tab:\n%s", out)
	}
	if out := plain(statsOf(40, 10, nil, habits).View()); !strings.Contains(out, "No sessions yet.") || strings.Contains(out, "0m") {
		t.Errorf("no sessions:\n%s", out)
	}
}

// The list scrolls to why a load failed, and never exceeds the size.
func TestNarrowScrollsAndFits(t *testing.T) {
	ss, habits := tenSubjects()
	for w := 0; w < 74; w++ {
		for h := 0; h <= 8; h++ {
			m := statsOf(w, h, ss, habits)
			m, _ = m.Update(dataLoadedMsg{loadErr: "no\nconnection " + strings.Repeat("x", 100)})
			seen := false
			for range 20 {
				lines := strings.Split(plain(m.View()), "\n")
				if len(lines) != max(1, h) {
					t.Fatalf("%dx%d: %d lines", w, h, len(lines))
				}
				for _, l := range lines {
					if lipgloss.Width(l) > w {
						t.Fatalf("%dx%d: %q", w, h, l)
					}
				}
				seen = seen || strings.Contains(strings.Join(lines, "\n"), "no connection")
				m = press(m, "down")
			}
			if !seen && w >= 14 && h > 0 {
				t.Fatalf("%dx%d: the reason is out of reach:\n%s", w, h, plain(m.View()))
			}
		}
	}
	m := press(statsOf(40, 3, ss, habits), "down")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 114, Height: 29})
	if out := plain(m.View()); !strings.Contains(out, "This week") || !strings.Contains(out, "j/k move") {
		t.Errorf("back to the pages:\n%s", out)
	}
}
