package stats

import (
	"fmt"
	"strings"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/charmbracelet/x/ansi"
)

// narrow reports a tab too small for the pages: it shows a plain list.
func narrow(w, h int) bool { return w < minW || h < minH }

type row struct{ name, value string }

// rows is the plain list: today, all time, the streak, this week and its
// subjects, and why the last load failed.
func (d *data) rows(note string) []row {
	out := []row{{name: "No sessions yet."}}
	if !d.from.IsZero() {
		from := monday(d.today)
		out = []row{{"Today", common.Hours(d.days[d.today.Format(dayKey)])}, {"All time", common.Hours(d.total)},
			{"Streak", fmt.Sprintf("%dd", d.streak.CurrentStreak)}, {"This week", common.Hours(d.span(from, 7))}}
		list, hours := d.bySize(from, from.AddDate(0, 0, 7))
		for _, i := range list {
			out = append(out, row{d.subjects[i].name, common.Hours(hours[i])})
		}
	}
	if note = clean(strings.Join(strings.Fields(note), " ")); note != "" {
		out = append(out, row{name: note})
	}
	return out
}

// plain draws the list, with the heatmap after the numbers when all of it
// fits.
func (p page) plain(rows []row, scroll int) {
	const numbers, heat = 3, 10
	if p.d.from.IsZero() || p.w < 20 || p.h < len(rows)+heat {
		p.list(rows, 0, scroll)
		return
	}
	p.list(rows[:numbers], 0, 0)
	if termBg == nil {
		// Marks in the terminal's own colour, small so the rows stay apart:
		// none, some, two hours and more.
		p.mono, p.shades = true, "·▫▫▪▪"
		p.faint.code, p.accent.code = "own", "own"
		for i := range p.tones {
			p.tones[i].code = "own"
		}
	}
	p.recentHeat(box{0, numbers + 1, p.w, 0})
	p.list(rows[numbers:], numbers+heat, 0)
}

func (p page) list(rows []row, top, scroll int) {
	// The values stand in one column, after the longest name there is room for.
	nameW := 0
	for _, r := range rows {
		if r.value != "" {
			nameW = max(nameW, ansi.StringWidth(r.name))
		}
	}
	nameW = max(0, min(nameW, p.w-10))
	rows = rows[max(0, min(scroll, len(rows)-p.h)):]
	for i, r := range rows[:max(0, min(p.h-top, len(rows)))] {
		y := top + i
		if r.value == "" {
			p.text(0, y, fit(r.name, p.w), p.muted, false)
			continue
		}
		p.text(0, y, fit(r.name, nameW), p.muted, false)
		x := 0
		if nameW > 0 {
			x = nameW + 2
		}
		p.text(x, y, fit(r.value, p.w-x), p.ink, false)
	}
}
