package stats

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// narrow reports a tab too small for the pages: it shows a plain list.
func narrow(w, h int) bool { return w < minW || h < minH }

type row struct{ name, value string }

// rows is the plain list: today, all time, the streak, this week and its
// subjects, and why the last load failed.
func (d *data) rows(note string) []row {
	out := []row{{name: "No sessions yet."}}
	if len(d.sessions) > 0 {
		from := monday(d.today)
		out = []row{{"Today", hm(d.days[d.today.Format(dayKey)])}, {"All time", total(d.total)},
			{"Streak", fmt.Sprintf("%dd", d.streak.CurrentStreak)}, {"This week", hm(d.span(from, 7))}}
		list, hours := d.bySize(from, from.AddDate(0, 0, 7))
		for _, i := range list {
			out = append(out, row{d.subjects[i].name, hm(hours[i])})
		}
	}
	if note = clean(strings.Join(strings.Fields(note), " ")); note != "" {
		out = append(out, row{name: note})
	}
	return out
}

func (p page) list(rows []row, scroll int) {
	// The values stand in one column, after the longest name there is room for.
	nameW := 0
	for _, r := range rows {
		if r.value != "" {
			nameW = max(nameW, ansi.StringWidth(r.name))
		}
	}
	nameW = max(0, min(nameW, p.w-10))
	rows = rows[max(0, min(scroll, len(rows)-p.h)):]
	for y, r := range rows[:min(p.h, len(rows))] {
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
