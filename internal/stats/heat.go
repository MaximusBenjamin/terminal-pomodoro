package stats

import (
	"cmp"
	"time"
)

func monday(d time.Time) time.Time { return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)) }

// square draws a day in the upper or lower half of a row, one column wide, so
// that the weeks and the days keep a gap.
func (p page) square(x, y, half, level int) {
	r := '▀'
	if half%2 == 1 {
		r = '▄'
	}
	p.set(x, y+half/2, p.mark(r, level), p.tones[level], false)
}

func (p page) mark(r rune, level int) rune {
	if p.mono {
		return p.shade(level)
	}
	return r
}

func (p page) shade(level int) rune { return []rune(cmp.Or(p.shades, "·░▒▓█"))[level] }

// heat draws weeks across and weekdays down, month names on top. Days before
// since are left out.
func (p page) heat(b box, first, last, since, today time.Time, days map[string]float64) {
	start := monday(first)
	for d, l := range []string{"M", "", "W", "", "F", "", "S"} {
		p.text(b.x, b.y+1+d, l, p.faint, false)
	}
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		n := int(day.Sub(start).Hours() / 24)
		x := b.x + 3 + n/7*2
		if day.Day() == 1 && x+3 <= b.x+b.w {
			p.text(x, b.y, day.Format("Jan"), p.monthColour(day, today, p.faint), false)
		}
		if !day.Before(since) {
			p.square(x, b.y+1, 2*(n%7)+1, tone(days[day.Format(dayKey)]))
		}
	}
}

// monthColour is the accent for this month, else other.
func (p page) monthColour(m, today time.Time, other rgb) rgb {
	if m.Year() == today.Year() && m.Month() == today.Month() {
		return p.accent
	}
	return other
}

// tone is the heat map step of a day's hours.
func tone(h float64) int {
	switch s := seconds(h); {
	case h <= 0:
		return 0
	case s < 1*3600:
		return 1
	case s < 2*3600:
		return 2
	case s < 4*3600:
		return 3
	}
	return 4
}

func (p page) legend(b box, r rune) {
	x := b.x + b.w
	for i := 4; i >= 0; i-- {
		name := []string{"none", "<1h", "1h+", "2h+", "4h+"}[i]
		x -= len(name)
		p.text(x, b.y, name, p.faint, false)
		p.set(x-2, b.y, p.mark(r, i), p.tones[i], false)
		x -= 4
	}
}
