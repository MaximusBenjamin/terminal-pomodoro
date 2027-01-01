package stats

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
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
	// Today gives up its week before the heat map scrolls out of view.
	if d.visible()[n] == 0 && h-2 >= heatFits {
		return 0
	}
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
		p.plain(d.rows(note), scroll)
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
	p.hint(b, n)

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

func (p page) hint(b box, n int) {
	shown := p.d.visible()
	keys := []string{"j/k", "move", fmt.Sprintf("1-%d", len(shown)), "page"}
	if p.d.maxBack(n) > 0 {
		moves := pages[shown[n]].moves
		keys = append(keys, "← →", moves)
		if p.back > 0 {
			keys = append(keys, "0", "this "+moves)
		}
	}
	x := b.x + 2
	for i := 0; i < len(keys); i += 2 {
		x = p.text(x, b.y+b.h, keys[i], p.muted, false) + 1
		x = p.text(x, b.y+b.h, keys[i+1], p.faint, false) + 3
	}
}

// figure is a large number with a sentence under it, in a row of numbers whose
// sentences have up to under lines.
func (p page) figure(b box, name, number, line string, under int) {
	p.text(b.x, b.y, name, p.ink, true)
	size, y := p.numberRows(), b.y+1
	extra := max(0, under-1)
	if b.h >= size+3+extra {
		y++
	}
	p.number(b.x, y, number)
	y += size
	if y < b.y+b.h-1-extra {
		y++
	}
	for i, l := range strings.Split(line, "\n") {
		p.text(b.x, y+i, l, p.muted, false)
	}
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
	if d.from.IsZero() {
		lines := []string{"No sessions yet."}
		if !d.told {
			lines = append(lines, "Start one on the Timer tab, or add one you already did on the Log tab.")
		}
		p.message(b, lines...)
		return
	}
	today := d.days[d.today.Format(dayKey)]
	figs := []fig{{"Today", common.Hours(today), d.todayLine()}, {"All time", common.Hours(d.total), d.totalLine()},
		{"Streak", fmt.Sprintf("%dd", d.streak.CurrentStreak), d.streakLine()}}
	if seconds(d.total) == seconds(today) {
		figs[1] = fig{}
	}
	// Too low for a panel each: one panel, with the week as a line.
	if b.h < 3+numbersH+heatPanelH {
		outer := b
		if outer.h == heatFits {
			// The bottom edge falls below the page, and Sunday takes its row.
			outer.h++
		}
		in := p.panel(outer)
		// A line under the tab can leave no row for the sentences.
		rows := 5
		if in.h < 13 {
			rows = 4
			for i := range figs {
				figs[i].line = ""
			}
		}
		q, at := p.setRow(drawn, in.w, figs)
		q.figureRow(box{in.x, in.y, in.w, rows}, figs, at)
		y := in.y + rows + min(1, max(0, in.h-14))
		p.recentHeat(box{in.x, y, in.w, 0})
		if y+9 <= in.y+in.h {
			p.weekLineAt(in.x, in.y+in.h-1, in.w)
		}
		return
	}
	// The largest numbers take a row more, and leave the week one to show in.
	from := drawn
	if b.h >= 4+numbersH+heatPanelH {
		from = smooth
	}
	var q page
	var at [3]int
	if b.w < 106 {
		q, at = p.setRow(from, b.w-4, figs)
	} else {
		q, at = p.setPanels(from, b.w, figs)
	}
	h := numbersH + q.numberRows() - 3
	if q.numbers > drawn {
		h = numbersH
	}
	if b.h >= 30 {
		h += 2
	}
	top, rest := b.rows(h)
	if q.numbers == smooth && h == numbersH+1 {
		// No row to spare, so the top edge goes above the page and the names
		// have a row under them.
		top.y, top.h = top.y-1, top.h+1
	}
	if b.w < 106 {
		q.figureRow(q.panel(top), figs, at)
	} else {
		q.figurePanels(top, figs, at)
	}
	_, rest = rest.rows(p.heatPanel(rest, b.h >= 30))
	p.weekSection(rest)
}

// heatFits is the lowest Today with the numbers and the whole heat map.
const numbersH, heatPanelH, heatFits = 7, 10, 13

type fig struct{ name, number, line string }

// textWidth is how many columns the longest line of s takes.
func textWidth(s string) (w int) {
	for _, l := range strings.Split(s, "\n") {
		w = max(w, len(l))
	}
	return w
}

// width is how many columns f takes.
func (p page) width(f fig) int {
	return max(len(f.name), textWidth(f.line), p.numberWidth(f.number))
}

// setRow is the page with the numbers that fit side by side in w columns, and
// the column each starts at. The smooth ones are spaced by their widths, the
// others stand at fixed places.
func (p page) setRow(from numberSet, w int, figs []fig) (page, [3]int) {
	var at [3]int
	p = p.fitting(from, func(p page) bool {
		if p.numbers == smooth {
			var ok bool
			at, ok = p.spaced(w, figs)
			return ok
		}
		width := func(i int) int { return p.numberWidth(figs[i].number) }
		at[2] = min(57, 70-max(width(2), textWidth(figs[2].line)))
		at[1] = min(30, at[2]-max(width(1)+3, textWidth(figs[1].line)+2))
		fits := at[1] >= max(width(0)+4, textWidth(figs[0].line)+1)
		for i := range at {
			at[i] = at[i] * w / 70
		}
		return fits
	})
	return p, at
}

// figureRow is the three large numbers side by side in one panel.
func (p page) figureRow(in box, figs []fig, at [3]int) {
	under := 1
	for _, f := range figs {
		under = max(under, strings.Count(f.line, "\n")+1)
	}
	for i, f := range figs {
		if f.name != "" {
			p.figure(box{in.x + at[i], in.y, 0, in.h}, f.name, f.number, f.line, under)
		}
	}
}

// setPanels is the page with the numbers that fit a panel each in w columns,
// and the widths of the panels: thirds, unless only the smooth numbers' own
// widths make room for them.
func (p page) setPanels(from numberSet, w int, figs []fig) (page, [3]int) {
	var wide [3]int
	p = p.fitting(from, func(p page) bool {
		third := (w - 4) / 3
		wide = [3]int{third, third, w - 4 - 2*third}
		even, spare := true, w-4
		for _, f := range figs {
			even = even && p.numberWidth(f.number) <= third-4
			spare -= p.width(f) + 4
		}
		if even || p.numbers != smooth {
			return even
		}
		for i, f := range figs {
			wide[i] = p.width(f) + 4 + spare/3
		}
		wide[2] = w - 4 - wide[0] - wide[1]
		return spare >= 0
	})
	return p, wide
}

// figurePanels is the three large numbers in a panel each.
func (p page) figurePanels(top box, figs []fig, wide [3]int) {
	for i, f := range figs {
		one := top
		if i < 2 {
			one, top = top.cols(wide[i])
		}
		if f.name != "" {
			p.figure(p.panel(one), f.name, f.number, f.line, 1)
		}
	}
}

// recentWeeks is the first day of the heatmap of the past year that fits in w
// columns, newest weeks first to stay.
func (d *data) recentWeeks(w int) (first time.Time, weeks int) {
	first, last := d.yearSpan()
	if f := d.from; f.After(first) {
		first = time.Date(f.Year(), f.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	if oldest := monday(last).AddDate(0, 0, -7*((w-3)/2-1)); oldest.After(first) {
		first = oldest
	}
	return first, int(monday(last).Sub(monday(first)).Hours()/168) + 1
}

// recentHeat is the month names and the seven days of the newest weeks that
// fit, from the top of b, in the middle.
func (p page) recentHeat(b box) {
	first, weeks := p.d.recentWeeks(b.w)
	b.x += max(0, (b.w-3-2*weeks)/2)
	p.heat(b, first, p.d.today, p.d.from, p.d.today, p.d.days)
}

// heatPanel draws the recent heatmap at the top of b, with what it shows and
// the key above it when titled, and returns the height it took.
func (p page) heatPanel(b box, titled bool) int {
	h := heatPanelH
	if titled {
		h += 2
	}
	in := p.panel(box{b.x, b.y, b.w, h})
	if titled {
		first, weeks := p.d.recentWeeks(in.w)
		start, _ := p.d.yearSpan()
		name := fmt.Sprintf("Past %d weeks", weeks)
		switch {
		case p.d.from.After(start) && !first.After(p.d.from):
			name = "Since " + p.d.from.Format("2 Jan")
		case !first.After(start):
			name = "Past 12 months"
		}
		x := p.text(in.x, in.y, name, p.ink, true)
		if x+40 <= in.x+in.w {
			p.legend(in, '■')
		}
		in.y += 2
	}
	p.recentHeat(in)
	return h
}

// The week's panel is at most this high, its bars 10 rows.
const weekPanelH = 17

// weekSection is the week in what room there is under the heatmap.
func (p page) weekSection(b box) {
	switch {
	case b.h >= 9:
		b.h = min(b.h, weekPanelH)
		p.weekPanel(p.panel(b))
	case b.h >= 3:
		b.h = 3
		in := p.panel(b)
		p.weekLineAt(in.x, in.y, in.w)
	case b.h >= 1:
		p.weekLineAt(b.x+2, b.y, b.w-4)
	}
}

// weekTitle is the shown week's Monday, its name and what to say beside it.
func (p page) weekTitle() (from time.Time, name, note string) {
	d := p.d
	from = monday(d.today).AddDate(0, 0, -7*p.back)
	if p.back == 0 {
		return from, "This week", d.weekLine()
	}
	layout := "2 Jan"
	if from.Year() != d.today.Year() {
		layout += " 2006"
	}
	return from, "Week of " + from.Format(layout), ""
}

// weekLineAt is the week in one line.
func (p page) weekLineAt(x, y, w int) {
	from, name, note := p.weekTitle()
	end := x + w
	x = p.text(x, y, name, p.ink, true)
	if sum := p.d.span(from, 7); sum > 0 {
		x = p.text(x+1, y, common.Hours(sum), p.ink, false)
	}
	if note != "" {
		p.text(x, y, fit(", "+note, end-x), p.muted, false)
	}
}

func (p page) weekPanel(b box) {
	d := p.d
	from, name, note := p.weekTitle()
	x := p.text(b.x, b.y, name, p.ink, true) + 2
	if sum := d.span(from, 7); sum > 0 {
		p.text(x, b.y, common.Hours(sum), p.ink, false)
	}
	p.right(b.x+b.w, b.y, note, p.muted, false)

	y := b.y + 2
	if b.h >= 7 {
		y++
	}
	labels := b.y + b.h - 2
	chart := box{b.x, y, b.w, labels - y}
	if b.h >= 14 {
		chart.h--
	}

	// The legend names the subjects that fit in a row; in the bars the rest
	// are grey.
	list, sums, days := d.weekBars(from)
	p.colours = p.apart(p.colours, list)
	items := make([]named, len(list))
	for i, s := range list {
		items[i] = named{d.subjects[s].name, p.colours[s], common.Hours(sums[s])}
		if d.told {
			items[i].col = p.faint // the bars do not show the subjects
		}
	}
	listed := p.legendRow(box{b.x, b.y + 1, b.w, 1}, items, 8)
	cols := make([]rgb, 0, listed+1)
	for _, i := range items[:listed] {
		cols = append(cols, i.col)
	}
	if d.told {
		cols = []rgb{p.accent}
		for i := range days {
			days[i] = []float64{d.days[from.AddDate(0, 0, i).Format(dayKey)]}
		}
	} else if listed < len(list) {
		cols = append(cols, p.faint)
		for i := range days {
			rest := 0.0
			for _, h := range days[i][listed:] {
				rest += h
			}
			days[i] = append(days[i][:listed], rest)
		}
	}

	// The bars are spread over the whole width.
	barW := b.w / 7 * 2 / 3
	at := make([]int, 7)
	top := 3.0
	for i := range days {
		at[i] = i * (b.w - barW) / 6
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
		under := func(row int, s string) {
			x := max(0, min(at[i]+(barW-len(s))/2, b.w-len(s)))
			p.text(b.x+x, row, s, col, day.Equal(d.today))
		}
		under(labels, day.Format("Mon"))
		if h > 0 {
			under(labels+1, common.Hours(h))
		}
	}
	p.bars(chart, days[:], at, barW, top, cols, p.surface)
}

// named is a line of the legend.
type named struct {
	name  string
	col   rgb
	value string
}

// legendRow names the items in one row, shortening the longest names to no
// less than least columns, then leaving out the last ones. It returns how many
// it named.
func (p page) legendRow(b box, items []named, least int) int {
	widths := make([]int, len(items))
	for i, l := range items {
		widths[i] = ansi.StringWidth(l.name)
	}
	more := func(n int) string {
		if n == len(items) {
			return ""
		}
		return fmt.Sprintf("+ %d more", len(items)-n)
	}
	used := func(n int) (sum int) {
		for i, l := range items[:n] {
			sum += 2 + widths[i] + 3
			if l.value != "" {
				sum += 1 + len(l.value)
			}
		}
		if m := more(n); m != "" {
			return sum + len(m)
		}
		return sum - 3
	}
	n := len(items)
	for n > 0 && used(n) > b.w {
		longest := 0
		for i := range widths[:n] {
			if widths[i] > widths[longest] {
				longest = i
			}
		}
		if widths[longest] > least {
			widths[longest]--
		} else {
			n--
		}
	}
	x := b.x
	for i, l := range items[:n] {
		p.set(x, b.y, '●', l.col, false)
		x = p.text(x+2, b.y, fit(l.name, widths[i]), p.muted, false)
		if l.value != "" {
			x = p.text(x+1, b.y, l.value, p.ink, false)
		}
		x += 3
	}
	if m := more(n); m != "" {
		p.text(x, b.y, m, p.muted, false)
	}
	return n
}

// curveSeries is the weekly hours of the subjects studied since first: the
// five with the most when there are more than six, and the rest as "Other".
// Told, it is all hours as one, without a name.
func (p page) curveSeries(first time.Time, weeks int) (series [][]float64, legend []named) {
	if p.d.told {
		all := make([]float64, weeks)
		for w := range all {
			all[w] = p.d.span(first.AddDate(0, 0, 7*w), 7)
		}
		return [][]float64{all}, []named{{col: p.accent}}
	}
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
		series, legend = append(series, s), append(legend, named{name: name, col: col})
	}
	for _, i := range top {
		add(p.d.subjects[i].name, p.colours[i], i)
	}
	if len(rest) > 0 {
		add("Other", p.faint, rest...)
	}
	return series, legend
}

// curveRows is the highest the curve is drawn with w columns of plot: a row
// for eight columns, from 10 rows to 20.
func curveRows(w int) int { return min(max(w/8, 10), 20) }

// overviewPage is the past year as one picture: hours a week, stacked by
// subject. Room under it goes to the heatmap.
func (p page) overviewPage(b box) {
	// The panel is 9 columns wider than the plot, and 6 rows higher.
	rows := min(curveRows(b.w-9), b.h-6)
	left := b.h - rows - 6
	figs := p.d.records()
	from := drawn
	if left >= 4+5 {
		from = smooth
	}
	q, shown, at := p.setRecords(from, b.w-4, figs)
	// The records' panel: names, numbers, two lines, and gaps if they fit.
	h := q.numberRows() + 5
	large := q.numbers < boldText && left >= h
	if large {
		if left >= h+2 {
			h += 2
		}
		// What is still left goes to the curve, up to half as much again.
		rows += min(left-h, rows/2)
	}
	top, rest := b.rows(rows + 6)
	p.curvePanel(p.panel(top))
	switch {
	case large:
		q.figureRow(q.panel(box{rest.x, rest.y, rest.w, h}), shown, at)
	case left >= 3:
		in := p.panel(box{rest.x, rest.y, rest.w, 3})
		p.recordLine(in.x, in.y, in.w, figs)
	}
}

// setRecords is the page with the largest numbers that fit the records side by
// side in w columns, spaced by their widths. The streak's two dates stand on
// two lines if that is what it takes. At boldText they do not fit.
func (p page) setRecords(from numberSet, w int, figs []fig) (page, []fig, [3]int) {
	wrapped := slices.Clone(figs)
	wrapped[2].line = strings.Replace(wrapped[2].line, " to ", " to\n", 1)
	var shown []fig
	var at [3]int
	p = p.fitting(from, func(p page) bool {
		for _, shown = range [][]fig{figs, wrapped} {
			var ok bool
			if at, ok = p.spaced(w, shown); ok {
				return true
			}
		}
		return false
	})
	return p, shown, at
}

// spaced is where the numbers start when they stand in w columns by their
// widths.
func (p page) spaced(w int, figs []fig) (at [3]int, fits bool) {
	// Between two numbers is room for four columns, between two of the lines
	// under them for two.
	apart := func(f fig) int { return max(p.numberWidth(f.number)+4, textWidth(f.line)+2) }
	first, last := apart(figs[0]), p.width(figs[2])
	slack := w - first - apart(figs[1]) - last
	return [3]int{0, first + slack/2, w - last}, slack >= 0
}

// recordLine is the records as text on one line, without their dates if those
// do not fit.
func (p page) recordLine(x, y, w int, figs []fig) {
	date := func(f fig) string {
		if f.line == "" {
			return ""
		}
		first, _, _ := strings.Cut(f.line, "\n")
		return ", " + first
	}
	used := 0
	for _, f := range figs {
		used += len(f.name) + 1 + len(f.number) + len(date(f)) + 3
	}
	dated := used-3 <= w
	for _, f := range figs {
		x = p.text(x, y, f.name, p.muted, false) + 1
		x = p.text(x, y, f.number, p.ink, true)
		if dated {
			x = p.text(x, y, date(f), p.faint, false)
		}
		x += 3
	}
}

func (p page) curvePanel(in box) {
	d := p.d
	p.text(in.x, in.y, "Hours a week", p.ink, true)
	if d.week() >= 5 {
		p.right(in.x+in.w, in.y, "usual week "+common.Hours(d.span(monday(d.today).AddDate(0, 0, -28), 28)/4), p.muted, false)
	}
	weeks := min(53, d.week())
	first := monday(d.today).AddDate(0, 0, -7*(weeks-1))
	series, legend := p.curveSeries(first, weeks)
	// This chart is large, so its labels are as bright as text.
	p.muted, p.faint = p.ink, p.ink
	if !d.told {
		p.legendRow(box{in.x, in.y + 1, in.w, 1}, legend, 4)
	}
	cols := make([]rgb, len(legend))
	for i, l := range legend {
		cols[i] = l.col
	}
	top := 0.0
	for w := range weeks {
		top = max(top, d.span(first.AddDate(0, 0, 7*w), 7))
	}

	end := in.y + in.h
	chart := box{in.x + 5, in.y + 3, in.w - 5, end - 1 - (in.y + 3)}
	p.text(in.x, chart.y, fmt.Sprintf("%.0fh", top), p.faint, false)
	// A round number near the middle, at its own height.
	step := 1.0
	switch {
	case top >= 20:
		step = 5
	case top >= 8:
		step = 2
	}
	if half := math.Round(top/2/step) * step; half > 0 && half < top {
		if y := chart.y + int(math.Round((1-half/top)*float64(chart.h))); y > chart.y && y < chart.y+chart.h {
			p.text(in.x, y, fmt.Sprintf("%.0fh", half), p.faint, false)
		}
	}
	p.stack(chart, series, cols, p.surface)
	for w := range weeks {
		day := first.AddDate(0, 0, 7*w+6)
		x := chart.x + w*(chart.w-1)/(weeks-1)
		if day.Day() <= 7 && x+3 <= chart.x+chart.w {
			p.text(x, end-1, day.Format("Jan"), p.faint, false)
		}
	}
}

func (p page) subjectsPage(b box) {
	d := p.d
	if d.told && len(d.subjects) == 0 {
		p.message(b, "No subjects yet.")
		return
	}
	if d.from.IsZero() {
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
		cols = append(cols, column{"this week", func(i int) string { return none(week[i], common.Hours) }})
	}
	if d.week() >= 5 && !d.told {
		usual := d.usualWeeks()
		cols = append(cols, column{"usual week", func(i int) string { return none(usual[i], common.Hours) }})
	}
	cols = append(cols, column{"all time", func(i int) string { return none(d.subjects[i].all, common.Hours) }})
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
		p.right(at["all time"], y, common.Hours(archivedHours), p.faint, false)
	}
}
