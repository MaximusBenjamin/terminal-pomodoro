package stats

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

var pages = []struct {
	name string
	draw func(page, box)
	// least is the height the page is drawn at; in less it scrolls.
	least func(*data) int
	moves string
	back  func(*data) int
	// from is the week of studying in which the page appears.
	from int
}{
	{"Today", page.todayPage, atLeast(16), "week", func(d *data) int { return max(0, d.week()-1) }, 0},
	{"Overview", page.overviewPage, atLeast(12), "", func(*data) int { return 0 }, 4},
	{"Year", page.yearPage, atLeast(16), "year", (*data).yearsBack, 4},
	{"Subjects", page.subjectsPage, (*data).subjectRows, "", func(*data) int { return 0 }, 0},
}

const (
	// The smallest the pages are drawn in, and the widest they get.
	minW, minH = 74, 8
	maxW       = 170
)

func atLeast(n int) func(*data) int { return func(*data) int { return n } }

// subjectRows is how high the Subjects page is with a line a subject.
func (d *data) subjectRows() int {
	active := 0
	for _, s := range d.subjects {
		if !s.archived {
			active++
		}
	}
	rows := active + 4
	if active < len(d.subjects) {
		rows += 2
	}
	return max(14, rows)
}

// visible is which pages there are: some wait for enough data.
func (d *data) visible() (out []int) {
	for i, p := range pages {
		if d.week() >= p.from {
			out = append(out, i)
		}
	}
	return out
}

// maxBack is how far back page n of the visible ones goes.
func (d *data) maxBack(n int) int { return pages[d.visible()[n]].back(d) }

// maxScroll is how many lines of page n are out of view in a height of h.
func (d *data) maxScroll(n, h int) int {
	return max(0, pages[d.visible()[n]].least(d)-(h-2))
}

// render draws page n of the visible ones in w by h: the page names, the page
// and the keys. note stands beside the names. A tab too small for that gets
// the plain list.
func render(d *data, pal palette, st style, n, back, scroll, w, h int, note string) *canvas {
	own := make([]string, len(d.subjects))
	for i, s := range d.subjects {
		own[i] = s.color
	}
	p := page{canvas: newCanvas(w, h, st), palette: pal, d: d, back: back, colours: pal.subjectColours(own)}
	if narrow(w, h) {
		if termBg == nil {
			// Unreported, so maybe light: only the terminal's own colour is
			// sure to show.
			p.muted.code, p.ink.code = "own", "own"
		}
		p.list(d.rows(note), scroll)
		return p.canvas
	}
	all := make([]int, len(d.subjects))
	for i := range all {
		all[i] = i
	}
	p.colours = p.apart(p.colours, all)
	cw := min(w, maxW)
	b := box{(w - cw) / 2, 1, cw, h - 2}
	hidden := d.maxScroll(n, h)
	p.names(b, n, note)
	p.hint(b, n, hidden > 0)

	body := p
	body.canvas = newCanvas(w, b.h+hidden, st)
	pages[d.visible()[n]].draw(body, box{b.x, 0, b.w, b.h + hidden})
	for y := range b.h {
		from := (y + max(0, min(scroll, hidden))) * w
		copy(p.cells[(b.y+y)*w+b.x:(b.y+y)*w+b.x+b.w], body.cells[from+b.x:from+b.x+b.w])
	}
	p.faults = append(p.faults, body.faults...)
	return p.canvas
}

func (p page) names(b box, on int, note string) {
	x := b.x + 2
	for i, v := range p.d.visible() {
		col := p.faint
		if i == on {
			col = p.accent
		}
		x = p.text(x, b.y-1, pages[v].name, col, false) + 3
	}
	end := b.x + b.w - 2
	p.right(end, b.y-1, fit(clean(strings.Join(strings.Fields(note), " ")), end-x), p.muted, false)
}

func (p page) hint(b box, n int, scrolls bool) {
	shown := p.d.visible()
	keys := []string{"tab", "next", fmt.Sprintf("1-%d", len(shown)), "page"}
	if p.d.maxBack(n) > 0 {
		moves := pages[shown[n]].moves
		keys = append(keys, "← →", moves)
		if p.back > 0 {
			keys = append(keys, "0", "this "+moves)
		}
	}
	if scrolls {
		keys = append(keys, "↑ ↓", "scroll")
	}
	x := b.x + 2
	for i := 0; i < len(keys); i += 2 {
		x = p.text(x, b.y+b.h, keys[i], p.muted, false) + 1
		x = p.text(x, b.y+b.h, keys[i+1], p.faint, false) + 3
	}
}

// figure is a large number with a sentence under it.
func (p page) figure(b box, name, number, line string) {
	p.text(b.x, b.y, name, p.ink, true)
	size, y := p.numberRows(), b.y+1
	if b.h >= size+4 {
		y++
	}
	p.number(b.x, y, number)
	y += size
	if y < b.y+b.h-1 {
		y++
	}
	p.text(b.x, y, line, p.muted, false)
}

func (p page) panel(b box) box { return p.canvas.panel(b, p.surface) }

func (p page) subject(x, y, w, i int, col rgb) {
	p.set(x, y, '●', p.colours[i], false)
	p.text(x+2, y, fit(p.d.subjects[i].name, w-2), col, false)
}

func (p page) message(b box, lines ...string) {
	b.h = min(b.h, len(lines)+4)
	in := p.panel(b)
	for i, l := range lines {
		col := p.muted
		if i == 0 {
			col = p.ink
		}
		p.text(in.x, in.y+1+i, l, col, i == 0)
	}
}

func (p page) todayPage(b box) {
	d := p.d
	if len(d.sessions) == 0 {
		p.message(b, "No sessions yet.", "Start one on the Timer tab, or add one you already did on the Log tab.")
		return
	}
	today := d.days[d.today.Format(dayKey)]
	type fig struct{ name, number, line string }
	figs := []fig{{"Today", hm(today), d.todayLine()}, {"All time", total(d.total), d.totalLine()},
		{"Streak", fmt.Sprintf("%dd", d.streak.CurrentStreak), d.streakLine()}}
	if seconds(d.total) == seconds(today) {
		figs[1] = fig{}
	}
	h := 7
	if b.h >= 20 {
		h = 9
	}
	top, rest := b.rows(h)
	if b.w < 106 {
		in := p.panel(top)
		var at [3]int
		p := p.fitting(func(p page) bool {
			width := func(i int) int { return p.numberWidth(figs[i].number) }
			at[2] = min(57, 70-max(width(2), len(figs[2].line)))
			at[1] = min(30, at[2]-max(width(1)+3, len(figs[1].line)+2))
			return at[1] >= max(width(0)+4, len(figs[0].line)+1)
		})
		for i, f := range figs {
			if f.name != "" {
				p.figure(box{in.x + at[i]*in.w/70, in.y, 0, in.h}, f.name, f.number, f.line)
			}
		}
	} else {
		n := (b.w - 4) / 3
		p := p.fitting(func(p page) bool {
			for _, f := range figs {
				if p.numberWidth(f.number) > n-4 {
					return false
				}
			}
			return true
		})
		for i, f := range figs {
			one := top
			if i < 2 {
				one, top = top.cols(n)
			}
			if f.name != "" {
				p.figure(p.panel(one), f.name, f.number, f.line)
			}
		}
	}
	rest.h = min(rest.h, 26)
	p.weekPanel(p.panel(rest))
}

func (p page) weekPanel(b box) {
	d := p.d
	from := monday(d.today).AddDate(0, 0, -7*p.back)
	name, note := "This week", d.weekLine()
	if p.back > 0 {
		layout := "2 Jan"
		if from.Year() != d.today.Year() {
			layout += " 2006"
		}
		name, note = "Week of "+from.Format(layout), ""
	}
	x := p.text(b.x, b.y, name, p.ink, true) + 2
	if sum := d.span(from, 7); sum > 0 {
		p.text(x, b.y, hm(sum), p.ink, false)
	}
	p.right(b.x+b.w, b.y, note, p.muted, false)

	listW, pitch := 26, 6
	if b.w >= 100 {
		listW = 41
		pitch = (b.w - listW - 3) / 7
	}
	barW := min(pitch-1, 10)
	if pitch > 6 {
		barW = min(pitch-2, 10)
	}
	y := b.y + 1
	if b.h >= 10 {
		y++
	}
	labels := b.y + b.h - 2
	chart := box{b.x, y, 7 * pitch, labels - y}
	if b.h >= 14 {
		chart.h--
	}

	// The list has the subjects that fit; in the bars the rest are grey.
	list, sums, days := d.weekBars(from)
	p.colours = p.apart(p.colours, list)
	end := b.y + b.h
	listed := len(list)
	if listed > end-y {
		listed = max(0, end-y-1)
	}
	cols := make([]rgb, 0, listed+1)
	for _, s := range list[:listed] {
		cols = append(cols, p.colours[s])
	}
	if listed < len(list) {
		cols = append(cols, p.faint)
		for i := range days {
			rest := 0.0
			for _, h := range days[i][listed:] {
				rest += h
			}
			days[i] = append(days[i][:listed], rest)
		}
	}

	top := 3.0
	for i := range days {
		day := from.AddDate(0, 0, i)
		h := d.days[day.Format(dayKey)]
		top = max(top, h)
		col := p.muted
		switch {
		case day.Equal(d.today):
			col = p.ink
		case day.After(d.today):
			col = p.faint
		}
		p.text(b.x+i*pitch, labels, day.Format("Mon"), col, day.Equal(d.today))
		if h > 0 {
			s := hm(h)
			if pitch == 6 && strings.Contains(s, "h ") {
				s = strings.TrimSuffix(strings.Replace(s, " ", "", 1), "m")
			}
			p.text(b.x+i*pitch, labels+1, s, col, day.Equal(d.today))
		}
	}
	p.bars(chart, days[:], pitch, barW, top, cols, p.surface)

	x = b.x + b.w - listW
	step := 1
	if b.h >= 10 && y+2*len(list)-1 <= end {
		step = 2
	}
	for _, s := range list[:listed] {
		p.subject(x, y, listW-8, s, p.muted)
		p.right(b.x+b.w, y, hm(sums[s]), p.ink, false)
		y += step
	}
	if listed < len(list) && y < end {
		p.text(x+2, y, fmt.Sprintf("+ %d more", len(list)-listed), p.muted, false)
	}
}

// named is a line of the legend.
type named struct {
	name string
	col  rgb
}

// curveSeries is the weekly hours of the subjects studied since first: the
// five with the most when there are more than six, and the rest as "Other".
func (p page) curveSeries(first time.Time, weeks int) (series [][]float64, legend []named) {
	list, _ := p.d.bySize(first, first.AddDate(0, 0, 7*weeks))
	p.colours = p.apart(p.colours, list)
	shown := len(list)
	if shown > 6 {
		shown = 5
	}
	top, rest := slices.Clone(list[:shown]), list[shown:]
	slices.Sort(top)
	weekly := make([][]float64, weeks)
	for w := range weeks {
		from := first.AddDate(0, 0, 7*w)
		weekly[w] = p.d.bySubject(from, from.AddDate(0, 0, 7))
	}
	add := func(name string, col rgb, subjects ...int) {
		s := make([]float64, weeks)
		for w := range weeks {
			for _, i := range subjects {
				s[w] += weekly[w][i]
			}
		}
		series, legend = append(series, s), append(legend, named{name, col})
	}
	for _, i := range top {
		add(p.d.subjects[i].name, p.colours[i], i)
	}
	if len(rest) > 0 {
		add("Other", p.faint, rest...)
	}
	return series, legend
}

// overviewPage is the past year as one picture: hours a week, stacked by
// subject.
func (p page) overviewPage(b box) {
	d := p.d
	in := p.panel(b)
	p.text(in.x, in.y, "Hours a week", p.ink, true)
	if d.week() >= 5 {
		p.right(in.x+in.w, in.y, fmt.Sprintf("usual week %.0fh", d.usualWeek(-1)), p.muted, false)
	}
	weeks := min(53, d.week())
	first := monday(d.today).AddDate(0, 0, -7*(weeks-1))
	series, legend := p.curveSeries(first, weeks)
	cols := make([]rgb, len(legend))
	for i, l := range legend {
		cols[i] = l.col
	}
	top := 0.0
	for w := range weeks {
		top = max(top, d.span(first.AddDate(0, 0, 7*w), 7))
	}

	end := in.y + in.h - p.legendRows(in, legend, false)
	p.legendRows(box{in.x, end, in.w, 0}, legend, true)
	if in.h >= 20 {
		end--
	}
	y := in.y + 1
	if in.h >= 12 {
		y++
	}
	chart := box{in.x + 5, y, in.w - 5, end - 1 - y}
	p.text(in.x, y, fmt.Sprintf("%.0fh", top), p.faint, false)
	p.stack(chart, series, cols, p.surface)
	for w := range weeks {
		day := first.AddDate(0, 0, 7*w+6)
		x := chart.x + w*(chart.w-1)/(weeks-1)
		if day.Day() <= 7 && x+3 <= chart.x+chart.w {
			p.text(x, end-1, day.Format("Jan"), p.faint, false)
		}
	}
}

// legendRows names every series, on one row if the full names fit and else
// three to a row. It returns the number of rows.
func (p page) legendRows(b box, legend []named, draw bool) int {
	entry := func(x, y, w int, l named) {
		p.set(x, y, '●', l.col, false)
		p.text(x+2, y, fit(l.name, w-2), p.muted, false)
	}
	wide := -4
	for _, l := range legend {
		wide += ansi.StringWidth(l.name) + 6
	}
	if wide <= b.w {
		x := b.x
		for _, l := range legend {
			if draw {
				entry(x, b.y, b.w, l)
			}
			x += ansi.StringWidth(l.name) + 6
		}
		return 1
	}
	for i, l := range legend {
		if draw {
			entry(b.x+i%3*((b.w+2)/3), b.y+i/3, (b.w+2)/3-2, l)
		}
	}
	return (len(legend) + 2) / 3
}

func (p page) subjectsPage(b box) {
	d := p.d
	if len(d.sessions) == 0 {
		p.message(b, "Your subjects appear here after the first session.")
		return
	}
	type column struct {
		name  string
		value func(i int) string
	}
	var cols []column
	none := func(h float64, f func(float64) string) string {
		if h == 0 {
			return "–"
		}
		return f(h)
	}
	if d.week() >= 2 {
		week := d.bySubject(monday(d.today), d.today.AddDate(0, 0, 1))
		cols = append(cols, column{"this week", func(i int) string { return none(week[i], hm) }})
	}
	if d.week() >= 5 {
		cols = append(cols, column{"usual week", func(i int) string { return none(d.usualWeek(i), hm) }})
	}
	cols = append(cols, column{"all time", func(i int) string { return none(d.subjects[i].all, total) }})
	ago := func(i int) string {
		if last := d.subjects[i].last; !last.IsZero() && d.ago(last) >= 2 {
			return fmt.Sprintf("%d days ago", d.ago(last))
		}
		return ""
	}
	var active []int
	archived, archivedHours, late := 0, 0.0, false
	for i, s := range d.subjects {
		if s.archived {
			archived++
			archivedHours += s.all
			continue
		}
		active = append(active, i)
		late = late || ago(i) != ""
	}
	if late {
		cols = append(cols, column{"last studied", ago})
	}

	step := 1
	if b.h >= 2*len(active)+8 {
		step = 2
	}
	b.h = min(b.h, step*(len(active)-1)+min(archived, 1)*2+5)
	in := p.panel(b)
	extra := max(0, min(14, (in.w-80)/len(cols)))
	x := in.x + in.w
	nameW := in.w
	at := map[string]int{}
	for i := len(cols) - 1; i >= 0; i-- {
		at[cols[i].name] = x
		p.right(x, in.y, cols[i].name, p.muted, false)
		w := len(cols[i].name) + 2 + extra
		x -= w
		nameW -= w
	}
	for row, i := range active {
		y := in.y + 2 + row*step
		p.subject(in.x, y, nameW, i, p.ink)
		for _, c := range cols {
			col := p.muted
			if c.name == "this week" || c.name == "all time" {
				col = p.ink
			}
			p.right(at[c.name], y, c.value(i), col, false)
		}
	}
	if archived > 0 {
		y := in.y + 2 + len(active)*step
		if step == 1 {
			y++
		}
		p.text(in.x+2, y, fmt.Sprintf("+ %d archived", archived), p.faint, false)
		p.right(at["all time"], y, total(archivedHours), p.faint, false)
	}
}

func (p page) yearPage(b box) {
	d := p.d
	first, last := d.yearSpan(p.back)
	name := "Past 12 months"
	switch {
	case p.back > 0:
		layout := "Jan 2006"
		if first.Year() == last.Year() {
			layout = "Jan"
		}
		name = first.Format(layout) + " to " + last.Format("Jan 2006")
	case d.first().After(first):
		name = "Since " + d.first().Format("2 Jan")
	}
	if d.first().After(first) {
		first = time.Date(d.first().Year(), d.first().Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	weeks := int(monday(last).Sub(monday(first)).Hours()/168) + 1
	heatRows := func(pitch int) int { return max(7, (7*pitch+1)/2) }
	pitch := 1
	for try := 2; try <= 3; try++ {
		if p.fits(try-1) && weeks*try+2 <= b.w-4 && heatRows(try)+9 <= b.h {
			pitch = try
		}
	}
	rows := heatRows(pitch) + 5
	blank := min(2, (b.h-rows-4)/2)
	top, rest := b.rows(rows + blank)
	in := p.panel(top)
	n := int(last.Sub(first).Hours()/24) + 1
	x := p.text(in.x, in.y, name, p.ink, true) + 2
	sum := total(d.span(first, n))
	if long := sum + " on " + dayCount(d.studied(first, n)); x+len(long)+36 <= in.x+in.w {
		sum = long
	}
	p.text(x, in.y, sum, p.muted, false)
	dot := '■'
	if pitch == 1 {
		dot = '▪'
	}
	p.legend(in, dot)
	in.y += 1 + min(blank, 1)
	p.heat(in, first, last, d.first(), d.today, pitch, d.days)
	y := in.y + 1 + heatRows(pitch) + blank/2
	unit := "h"
	if pitch == 1 {
		p.text(in.x, y, "h", p.faint, false)
		unit = ""
	}
	for m := first; !m.After(last); m = m.AddDate(0, 1, 0) {
		if h := d.span(m, m.AddDate(0, 1, -1).Day()); h > 0 {
			week := int(monday(m).Sub(monday(first)).Hours() / 168)
			p.text(in.x+3+week*pitch, y, fmt.Sprintf("%.0f%s", h, unit), p.monthColour(m, d.today, p.muted), false)
		}
	}

	recs := d.records()
	if b.w >= 106 && rest.h >= 7 {
		rest.h = min(rest.h, 9)
		var need []int
		spare := 0
		p := p.fitting(func(p page) bool {
			need, spare = nil, b.w-6
			for _, r := range recs {
				need = append(need, max(len(r.name), len(r.when), p.numberWidth(r.number))+4)
				spare -= need[len(need)-1]
			}
			return spare >= 0
		})
		for i, r := range recs {
			one := rest
			if i < 3 {
				one, rest = rest.cols(need[i] + spare/4)
			}
			p.figure(p.panel(one), r.name, r.number, r.when)
		}
		return
	}
	rest.h = 4
	in = p.panel(rest)
	for i, r := range recs {
		x := in.x + []int{0, 21, 39, 55}[i]*in.w/70
		p.text(x, in.y, r.name, p.muted, false)
		if r.name == "Longest streak" {
			unit := "days"
			if r.number == "1d" {
				unit = "day"
			}
			p.text(p.text(x, in.y+1, strings.TrimSuffix(r.number, "d"), p.ink, true)+1, in.y+1, unit, p.faint, false)
			continue
		}
		x = p.words(x, in.y+1, r.number)
		p.text(x, in.y+1, ", "+r.when, p.muted, false)
	}
}
