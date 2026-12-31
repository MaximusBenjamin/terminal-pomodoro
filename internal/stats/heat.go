package stats

import (
	"cmp"
	"time"
)

func monday(d time.Time) time.Time { return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)) }

// fits says if squares of this size can be drawn. With fullEdges only those
// that need no half rows once drawn one smaller.
func (p page) fits(size int) bool {
	return size == 1 || !p.mono && (!p.fullEdges || size%2 == 1)
}

// square draws a day. A column is half as wide as a row is high, so a square
// is size columns by size half rows, and one of each is the gap. Size 0 is for
// a week in every column, where only a character with its own margin has a gap.
func (p page) square(x, y, half, size, level int) {
	col := p.tones[level]
	if size == 0 {
		p.set(x, y+half, p.mark('▪', level), col, false)
		return
	}
	if p.fullEdges && size > 1 {
		size--
	}
	for i := x; i < x+size; i++ {
		for row := half / 2; row <= (half+size-1)/2; row++ {
			upper, lower := row*2 >= half, row*2+1 < half+size
			switch {
			case p.mono:
				p.set(i, y+row, p.shade(level), col, false)
			case upper && lower && !p.flat:
				p.fill(i, y+row, 1, col)
			case upper && lower:
				p.set(i, y+row, '█', col, false)
			case upper:
				p.set(i, y+row, '▀', col, false)
			default:
				p.set(i, y+row, '▄', col, false)
			}
		}
	}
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
func (p page) heat(b box, first, last, since, today time.Time, pitch int, days map[string]float64) {
	start := monday(first)
	offset := 0
	if pitch == 2 {
		offset = 1
	}
	at := func(d int) int { return d*pitch + offset }
	for d, l := range []string{"M", "", "W", "", "F", "", "S"} {
		y := at(d) / 2
		if pitch == 1 {
			y = d
		}
		p.text(b.x, b.y+1+y, l, p.faint, false)
	}
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		n := int(day.Sub(start).Hours() / 24)
		x := b.x + 3 + n/7*pitch
		if day.Day() == 1 && x+3 <= b.x+b.w {
			p.text(x, b.y, day.Format("Jan"), p.monthColour(day, today, p.faint), false)
		}
		if !day.Before(since) {
			p.square(x, b.y+1, at(n%7), pitch-1, tone(days[day.Format(dayKey)]))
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
	switch {
	case h <= 0:
		return 0
	case h < 1:
		return 1
	case h < 2:
		return 2
	case h < 4:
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
