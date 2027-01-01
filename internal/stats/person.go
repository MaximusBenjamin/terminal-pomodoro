package stats

import (
	"cmp"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

// Person is somebody the Board opened, and what it adds to their pages.
type Person struct {
	api.UserProfile
	Note string      // why the last read failed
	Keys [][2]string // the Board's own keys, those to keep in little room first
}

// Show puts a person on the pages, in w by h. When that is you, it is what
// your Stats show, once they are loaded.
func (m *Pages) Show(who Person, mine Pages, now time.Time, w, h int) {
	m.who = &who
	m.data, m.loadErr = toldData(who.UserProfile, now), who.Note
	if who.IsMe && mine.data != nil {
		m.data, m.loadErr = mine.data, cmp.Or(who.Note, mine.loadErr)
	}
	m.width, m.height = w, h
	m.keep()
	// Beside the page names the pages are as high as in Stats.
	room := min(w, maxW) - 4
	for _, v := range m.data.visible() {
		room -= len(pages[v].name) + 3
	}
	m.head = headOf(who.UserProfile, now, room)
	m.beside = !narrow(w, h) && m.loadErr == "" && len(m.head) == 1 && !strings.Contains(m.head[0][0].text, "…")
	if m.beside {
		return
	}
	m.head = headOf(who.UserProfile, now, min(w, maxW)-4)
	m.head = m.head[:min(len(m.head), max(1, h-2))]
	m.height = max(1, h-len(m.head))
	if narrow(m.width, m.height) {
		m.height = max(1, m.height-1) // the Board's keys take the last line
	}
}

// toldData is the hours of a person as the server tells them, with their
// running timer counted in, as on the Board.
func toldData(p api.UserProfile, now time.Time) *data {
	d := &data{told: true, whose: "their", days: map[string]float64{}, total: p.TotalHours,
		longest: p.BestStreak, streak: StreakResult{CurrentStreak: p.CurrentStreak}}
	if p.IsMe {
		d.whose = "your"
	}
	// Their own day, as the server worked it out.
	today, err := time.Parse(dayKey, p.TodayKey)
	if err != nil {
		today = keyDate(dayOf(now))
	}
	d.today = today

	subjects := topics{byName: map[string]*topic{}}
	for _, s := range p.Subjects {
		t := subjects.add(s.Name, s.Color, s.Archived)
		t.all += s.Hours
		t.week += s.WeekHours
		if last := keyDate(s.LastDay); last.After(t.last) {
			t.last = last
		}
	}
	for k, h := range p.Days {
		d.days[k] = h
	}
	if p.StudyingSince != nil {
		h := max(0, now.Sub(*p.StudyingSince).Hours())
		d.days[today.Format(dayKey)] += h
		d.total += h
		if clean(p.StudyingSubject) != "" {
			t := subjects.add(p.StudyingSubject, p.StudyingColor, false)
			t.all += h
			t.week += h
			t.last = today
		}
	}
	for k, h := range d.days {
		if day := keyDate(k); h > 0 && !day.After(today) && (d.from.IsZero() || day.Before(d.from)) {
			d.from = day
		}
	}
	for _, t := range subjects.bySize() {
		d.subjects = append(d.subjects, *t)
	}
	return d
}

// piece is a part of the lines that say who it is.
type piece struct {
	text string
	kind int
}

const (
	isName = iota
	isJoined
	isStudying
	isPaused
)

// headOf is who it is, when they joined and what they are doing now, on as few
// lines of w columns as it takes. A long name gives way to stay on one.
func headOf(p api.UserProfile, now time.Time, w int) [][]piece {
	const gap, leastName = 3, 20
	w = max(1, w)
	var rest []piece
	if !p.JoinedAt.IsZero() {
		rest = append(rest, piece{"joined " + p.JoinedAt.Local().Format("Jan 2006"), isJoined})
	}
	live := func(what, subject string, d time.Duration, kind int) {
		if subject = clean(subject); subject != "" {
			what += " " + fit(subject, 24)
		}
		rest = append(rest, piece{fit(what+" · "+common.Hours(d.Hours()), w), kind})
	}
	switch {
	case p.StudyingSince != nil:
		live("● studying", p.StudyingSubject, now.Sub(*p.StudyingSince), isStudying)
	case p.PausedSeconds != nil:
		live("❚❚ paused", p.PausedSubject, time.Duration(*p.PausedSeconds)*time.Second, isPaused)
	}

	you := ""
	if p.IsMe {
		you = " (you)"
	}
	room := w
	for _, r := range rest {
		room -= gap + ansi.StringWidth(r.text)
	}
	if room < leastName {
		room = w
	}
	name := fit(cmp.Or(clean(p.DisplayName), "Someone"), max(1, room-len(you))) + you
	lines, used := [][]piece{{{fit(name, w), isName}}}, ansi.StringWidth(name)
	for _, r := range rest {
		size := ansi.StringWidth(r.text)
		if used+gap+size > w {
			lines, used = append(lines, nil), -gap
		}
		lines[len(lines)-1] = append(lines[len(lines)-1], r)
		used += gap + size
	}
	return lines
}

// framed is the drawn pages with the person beside their names or above them,
// and the Board's keys beside those of the page: on a line of their own under
// the plain list.
func (m Pages) framed(body *canvas, pal palette) *canvas {
	small := narrow(m.width, m.height)
	left, end := (m.width-min(m.width, maxW))/2+2, (m.width+min(m.width, maxW))/2-2
	col := map[int]rgb{isName: pal.accent, isJoined: pal.muted,
		isStudying: pal.subjectColour(string(theme.ColorSuccess)), isPaused: pal.subjectColour(string(theme.ColorWarning))}
	if small {
		left, end = 0, m.width
		if termBg == nil {
			pal.muted.code, pal.faint.code = "own", "own"
			for k := range col {
				col[k] = rgb{code: "own"}
			}
		}
	}

	head := newCanvas(m.width, len(m.head), body.style)
	if m.beside {
		head = &canvas{w: m.width, h: 1, style: body.style, cells: body.cells[:body.w]}
	}
	for y, line := range m.head {
		x := left
		if m.beside {
			x = end + 3
			for _, p := range line {
				x -= ansi.StringWidth(p.text) + 3
			}
		}
		for _, p := range line {
			x = head.text(x, y, p.text, col[p.kind], p.kind == isName) + 3
		}
	}

	foot := newCanvas(m.width, 1, body.style)
	if !small {
		foot = &canvas{w: m.width, h: 1, style: body.style, cells: body.cells[(body.h-1)*body.w:]}
	}
	from := left
	for x := range foot.cells {
		if foot.cells[x].s != " " {
			from = x + 4
		}
	}
	keys := m.who.Keys
	width := func() (w int) {
		for _, k := range keys {
			w += ansi.StringWidth(k[0]+k[1]) + 4
		}
		return w - 3
	}
	for len(keys) > 0 && width() > end-from {
		keys = keys[:len(keys)-1]
	}
	x := end - width()
	if small {
		x = left
	}
	for _, k := range keys {
		x = foot.text(x, 0, k[0], pal.muted, false) + 1
		x = foot.text(x, 0, k[1], pal.faint, false) + 3
	}

	body.faults = append(append(body.faults, head.faults...), foot.faults...)
	if m.beside {
		return body
	}
	all := &canvas{w: m.width, h: head.h + body.h, style: body.style, cells: append(head.cells, body.cells...), faults: body.faults}
	if small {
		all.h, all.cells = all.h+1, append(all.cells, foot.cells...)
	}
	return all
}
