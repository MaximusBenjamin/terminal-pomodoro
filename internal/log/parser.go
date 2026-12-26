package log

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// ParsedSession is the result of parsing a natural language session input.
type ParsedSession struct {
	DurationSecs int
	HabitID      int
	HabitName    string
	StartTime    time.Time
	EndTime      time.Time
	Placed       bool // no time was typed: StartTime is only a guess
}

var dateWords = map[string]bool{
	"today": true, "yesterday": true,
	"monday": true, "tuesday": true, "wednesday": true, "thursday": true,
	"friday": true, "saturday": true, "sunday": true,
	"mon": true, "tue": true, "wed": true, "thu": true, "fri": true, "sat": true, "sun": true,
}

var weekdays = map[string]time.Weekday{
	"monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday,
	"thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday, "sunday": time.Sunday,
	"mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday, "sun": time.Sunday,
}

var monthNames = map[string]time.Month{
	"jan": time.January, "january": time.January,
	"feb": time.February, "february": time.February,
	"mar": time.March, "march": time.March,
	"apr": time.April, "april": time.April,
	"may": time.May,
	"jun": time.June, "june": time.June,
	"jul": time.July, "july": time.July,
	"aug": time.August, "august": time.August,
	"sep": time.September, "september": time.September,
	"oct": time.October, "october": time.October,
	"nov": time.November, "november": time.November,
	"dec": time.December, "december": time.December,
}

// The only words that may be there without meaning anything.
var fillerWords = map[string]bool{"from": true, "at": true, "on": true}

// Small words that alone never stand for the start of a subject name.
var smallWords = map[string]bool{
	"at": true, "on": true, "from": true, "to": true, "til": true, "till": true, "until": true,
}

// Each pattern must cover its words completely.
const clock = `\d{1,2}(?::\d{2})?(?: ?(?:am|pm))?`

// A length: a whole number, or one with a decimal that cannot be read as
// minutes. "1.30h" and "1,000m" are not understood.
const amount = `\d+(?:\.(?:\d|00|25|50|75))?`

var (
	// "30m", "45 minutes"
	minutesRe = regexp.MustCompile(`(?i)^(` + amount + `) ?(?:m|min|mins|minutes?)$`)
	// "2h", "1.5h", "1h30", "1h30m", "1h 30 min". The minutes after an hour
	// unit are glued to it or carry their own unit: a bare "1h 30" is not read.
	hoursRe = regexp.MustCompile(
		`(?i)^(` + amount + `) ?(?:h|hrs?|hours?)(?:(\d{1,2})| ?(\d+) ?(?:m|min|mins|minutes?))?$`)
	// "42s", "42 sec", "42 seconds"
	secondsRe = regexp.MustCompile(`(?i)^(\d+) ?(?:s|sec|secs|seconds?)$`)
	// "1pm to 2pm", "13:00-14:00"
	rangeRe = regexp.MustCompile(
		`(?i)^(` + clock + `) ?(?:[-–]|to|til|till|until) ?(` + clock + `)$`)
	// The end of a time written with am or pm
	halfDayRe = regexp.MustCompile(`(?i)[ap]m$`)
	// A word that can belong to the number before it: "1:00 pm", "30 min"
	unitRe = regexp.MustCompile(`(?i)^(?:am|pm|m|mins?|minutes?|h|hrs?|hours?|s|secs?|seconds?)$`)
	// "1pm", "1:30 pm", "13:00"; a bare "13" is not a start time
	startRe = regexp.MustCompile(`(?i)^(?:\d{1,2}(?::\d{2})? ?(?:am|pm)|\d{1,2}:\d{2})$`)

	isoDateRe    = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	fullDateRe   = regexp.MustCompile(`^(\d{1,2})([/.\-])(\d{1,2})([/.\-])(\d+)$`)
	shortDateRe  = regexp.MustCompile(`^(\d{1,2})[/\-](\d{1,2})$`)
	dayNumberRe  = regexp.MustCompile(`(?i)^(\d{1,2})(?:st|nd|rd|th)?$`)
	yearNumberRe = regexp.MustCompile(`^\d{4}$`)
	numberRe     = regexp.MustCompile(`(?i)^\d+(?:\.\d+)?(?:st|nd|rd|th)?$`)
	clockRe      = regexp.MustCompile(`(?i)^` + clock + `$`)
	// Date-like tokens: 01/04/2026, 2026-04-01, 1/4, 01-04
	dateTokenRe = regexp.MustCompile(`^\d{1,4}[/\-.]\d{1,2}(?:[/\-.]\d{2,4})?$`)
)

const (
	maxSessionSecs = 2 * 60 * 60
	// How far past now a session may end, for a clock that runs behind.
	futureGrace = 5 * time.Minute
)

var (
	errCouldNotParse = errors.New(`could not parse. Examples: "30m math", "1pm to 2pm programming", "1:30pm-2:30pm math yesterday"`)
	errLength        = error(api.ErrTooLong)
	errFuture        = errors.New("That ends in the future.")
	errTooOld        = errors.New("Sessions start in 2020 at the earliest.")
	errShortYear     = errors.New("Write the year in full, like 5/12/2025.")
	errWhichHalf     = errors.New("Morning or evening? Write am or pm, or 13:00.")
)

func unknownError(words []string) error {
	return fmt.Errorf("I don't understand \"%s\". Nothing was saved.", strings.Join(words, " "))
}

// ParseSessionInput parses a hand-typed session. Accepted, in any order:
//
//	"30m math", "1h30 programming", "42s finance"
//	"1pm to 2pm programming", "1:30pm - 2:30 pm math"
//	"from 1pm to 2pm programming yesterday"
//	"programming 30m at 9am 25 march 2025"
//
// A range with am or pm on one side only is the shorter reading; one that may
// be morning or evening is refused.
//
// The text is either fully understood or refused: every word must be used
// exactly once, as the subject, one length or time range, an optional start
// time (with a length), an optional date, or one of "from", "at", "on".
func ParseSessionInput(input string, habits []common.Habit) (ParsedSession, error) {
	return parseSession(input, habits, time.Now())
}

// parseSession is ParseSessionInput at a given time.
func parseSession(input string, habits []common.Habit, now time.Time) (ParsedSession, error) {
	return parse(input, habits, now, 0)
}

// parse is parseSession for a new session (had is 0), or for the edit of one of
// had seconds, which may stay over 2 hours as long as its length is not changed.
func parse(input string, habits []common.Habit, now time.Time, had int) (ParsedSession, error) {
	now = now.Local()
	words := strings.Fields(tidy(input))
	if len(words) == 0 {
		return ParsedSession{}, fmt.Errorf("empty input")
	}

	parts := make([][]part, len(words))
	for i := range words {
		parts[i] = partsAt(words[i:], now)
	}

	// The first subject that leaves only understood words wins. If none does,
	// explain the one that leaves the fewest unknown.
	var closest *reading
	all := subjects(words, habits)
	for i, s := range all {
		r := read(words, parts, s.from, s.to)
		if r.understood() {
			// Two subjects typed in full that both fit: do not guess.
			for _, o := range all[i+1:] {
				if s.full && o.full && o.habit.ID != s.habit.ID && read(words, parts, o.from, o.to).understood() {
					first, second := s, o
					if o.from < s.from {
						first, second = o, s
					}
					return ParsedSession{}, fmt.Errorf("Which subject: \"%s\" or \"%s\"?",
						first.habit.Name, second.habit.Name)
				}
			}
			return r.session(s.habit, now, had)
		}
		if closest == nil || len(r.unknown) < len(closest.unknown) {
			closest = &r
		}
	}
	if closest != nil {
		return ParsedSession{}, closest.err(now)
	}

	// No subject: read the whole text to tell a wrong name from nonsense.
	r := read(words, parts, len(words), len(words))
	if r.quantity == nil {
		return ParsedSession{}, errCouldNotParse
	}
	return ParsedSession{}, habitError(r.unknown, habits)
}

// tidy collapses spaces. A comma between two digits is a decimal point; any
// other comma is a space.
func tidy(s string) string {
	b := []byte(s)
	isDigit := func(i int) bool { return i >= 0 && i < len(b) && b[i] >= '0' && b[i] <= '9' }
	for i := range b {
		if b[i] != ',' {
			continue
		}
		if isDigit(i-1) && isDigit(i+1) {
			b[i] = '.'
		} else {
			b[i] = ' '
		}
	}
	return strings.Join(strings.Fields(string(b)), " ")
}

// subject is a habit named by words[from:to].
type subject struct {
	from, to int
	habit    common.Habit
	full     bool // the whole name, not only its start
}

// subjects lists where a habit may be named, best first: full names (longest,
// then leftmost), then starts of exactly one name (longest, then leftmost).
// A forgotten subject must stay forgotten, so words that have another job are
// not taken for one.
func subjects(words []string, habits []common.Habit) []subject {
	tidied := make([]common.Habit, len(habits))
	original := map[int]common.Habit{}
	for i, h := range habits {
		original[h.ID] = h
		h.Name = tidy(h.Name)
		tidied[i] = h
	}

	var full, prefix []subject
	for from := range words {
		plain := true // no date word, month, number, time or length in the run
		small := true // only small words in the run
		for to := from + 1; to <= len(words); to++ {
			run := strings.Join(words[from:to], " ")
			plain = plain && !isDateTimeOrLength(words[to-1])
			small = small && smallWords[strings.ToLower(words[to-1])]
			// The "pm" of "1:00 pm" and the "min" of "1h30 min".
			if to == from+1 && from > 0 && unitRe.MatchString(run) && endsInNumber(words[from-1]) {
				continue
			}
			for _, h := range tidied {
				if strings.EqualFold(run, h.Name) {
					full = append(full, subject{from, to, original[h.ID], true})
					break
				}
			}
			if !plain || small {
				continue
			}
			if h, err := matchHabit(run, tidied); err == nil {
				prefix = append(prefix, subject{from, to, original[h.ID], false})
			}
		}
	}

	length := func(s subject) int {
		return utf8.RuneCountInString(strings.Join(words[s.from:s.to], " "))
	}
	longestFirst := func(a, b subject) int {
		return cmp.Or(cmp.Compare(length(b), length(a)), cmp.Compare(a.from, b.from))
	}
	slices.SortStableFunc(full, longestFirst)
	slices.SortStableFunc(prefix, longestFirst)
	return append(full, prefix...)
}

// endsInNumber reports whether a unit may follow w.
func endsInNumber(w string) bool {
	last := w[len(w)-1]
	return last >= '0' && last <= '9' && !dateTokenRe.MatchString(w)
}

func isDateTimeOrLength(w string) bool {
	if _, ok := lengthOf(w); ok {
		return true
	}
	lower := strings.ToLower(w)
	_, month := monthNames[lower]
	return month || dateWords[lower] || dateTokenRe.MatchString(w) ||
		numberRe.MatchString(w) || clockRe.MatchString(w) || rangeRe.MatchString(w)
}

type partKind int

const (
	fillerPart partKind = iota
	lengthPart
	rangePart
	startPart
	datePart
)

// part is one meaning of the next few words.
type part struct {
	kind      partKind
	words     int
	secs      float64    // lengthPart
	hoursOnly bool       // lengthPart written as hours alone
	from, to  parsedTime // rangePart; a startPart uses from
	unclear   bool       // rangePart that may be morning or evening
	day       time.Time  // datePart
	problem   error      // datePart that names no usable day
}

// partsAt lists what the words can mean from the first one on, longest first.
func partsAt(words []string, now time.Time) []part {
	var parts []part
	for n := min(len(words), 5); n > 0; n-- {
		text := strings.Join(words[:n], " ")
		add := func(p part) {
			p.words = n
			parts = append(parts, p)
		}

		if n == 1 && fillerWords[strings.ToLower(text)] {
			add(part{kind: fillerPart})
		}
		if p, ok := lengthOf(text); ok {
			add(p)
		}
		// One word like "9-10" is a date, not a range.
		if m := rangeRe.FindStringSubmatch(text); m != nil && (n > 1 || !dateTokenRe.MatchString(text)) {
			from, errFrom := parseTimeOfDay(m[1])
			to, errTo := parseTimeOfDay(m[2])
			if m[2] == "24:00" { // midnight, at the end of the day only
				to, errTo = parsedTime{24, 0}, nil
			}
			if errFrom == nil && errTo == nil {
				from, to, unclear := settleRange(m[1], m[2], from, to)
				add(part{kind: rangePart, from: from, to: to, unclear: unclear})
			}
		}
		if startRe.MatchString(text) {
			if at, err := parseTimeOfDay(text); err == nil {
				add(part{kind: startPart, from: at})
			}
		}
		if day, problem, ok := dateOf(words[:n], now); ok {
			add(part{kind: datePart, day: day, problem: problem})
		}
	}
	return parts
}

// settleRange decides between morning and evening for a range typed as a and
// b. A time is open when it has no am or pm, an hour from 1 to 12 and no
// leading 0. An open time next to one with am or pm takes whichever makes the
// shorter session. Two open times are unclear, unless both have minutes and
// the second is later, as on a 24-hour clock.
func settleRange(a, b string, from, to parsedTime) (_, _ parsedTime, unclear bool) {
	open := func(s string, t parsedTime) bool {
		return !halfDayRe.MatchString(s) && s[0] != '0' && t.hour >= 1 && t.hour <= 12
	}
	minutes := func(t parsedTime) int { return t.hour*60 + t.min }
	// From one time to the next time it is the other: 1 minute to 24 hours.
	length := func(from, to parsedTime) int {
		return (minutes(to)-minutes(from)-1+24*60)%(24*60) + 1
	}
	otherHalf := func(t parsedTime) parsedTime { return parsedTime{(t.hour + 12) % 24, t.min} }

	switch openA, openB := open(a, from), open(b, to); {
	case openA && openB:
		later := strings.Contains(a, ":") && strings.Contains(b, ":") && minutes(to) > minutes(from)
		return from, to, !later
	case openA && halfDayRe.MatchString(b):
		if length(otherHalf(from), to) < length(from, to) {
			from = otherHalf(from)
		}
	case openB && halfDayRe.MatchString(a):
		if length(from, otherHalf(to)) < length(from, to) {
			to = otherHalf(to)
		}
	}
	return from, to, false
}

func lengthOf(text string) (part, bool) {
	number := func(s string) float64 {
		f, _ := strconv.ParseFloat(s, 64) // "" is 0, a huge number is +Inf
		return f
	}
	p := part{kind: lengthPart}
	if m := minutesRe.FindStringSubmatch(text); m != nil {
		p.secs = number(m[1]) * 60
	} else if m := secondsRe.FindStringSubmatch(text); m != nil {
		p.secs = number(m[1])
	} else if m := hoursRe.FindStringSubmatch(text); m != nil {
		p.secs = number(m[1])*3600 + (number(m[2])+number(m[3]))*60
		p.hoursOnly = m[2] == "" && m[3] == ""
	} else {
		return part{}, false
	}
	return p, true
}

// dateIn is t's calendar day. Days are held in UTC, where every day has a
// midnight: clocks going forward skip it in some time zones.
func dateIn(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// dateOf reads all of words as one date. ok says they are meant as a date;
// problem says why it names no day.
func dateOf(words []string, now time.Time) (day time.Time, problem error, ok bool) {
	text := strings.Join(words, " ")
	today := dateIn(now)

	// calendar refuses days that do not exist, such as 31/02.
	calendar := func(y, m, d int) (time.Time, error, bool) {
		t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if t.Year() != y || int(t.Month()) != m || t.Day() != d {
			return time.Time{}, fmt.Errorf("%s is not a date.", text), true
		}
		return t, nil, true
	}
	atoi := func(s string) int {
		n, _ := strconv.Atoi(s)
		return n
	}

	switch len(words) {
	case 1:
		lower := strings.ToLower(text)
		if lower == "today" {
			return today, nil, true
		}
		if lower == "yesterday" {
			return today.AddDate(0, 0, -1), nil, true
		}
		if target, found := weekdays[lower]; found {
			// The latest one before today.
			d := today.AddDate(0, 0, -1)
			for d.Weekday() != target {
				d = d.AddDate(0, 0, -1)
			}
			return d, nil, true
		}
		if _, found := monthNames[lower]; found {
			return time.Time{}, fmt.Errorf("Which day in %s?", text), true
		}
		if m := isoDateRe.FindStringSubmatch(text); m != nil {
			return calendar(atoi(m[1]), atoi(m[2]), atoi(m[3]))
		}
		if m := fullDateRe.FindStringSubmatch(text); m != nil && m[2] == m[4] {
			switch len(m[5]) {
			case 4:
				return calendar(atoi(m[5]), atoi(m[3]), atoi(m[1]))
			case 2:
				return time.Time{}, errShortYear, true
			}
			return time.Time{}, fmt.Errorf("%s is not a date.", text), true
		}
		if m := shortDateRe.FindStringSubmatch(text); m != nil {
			return calendar(now.Year(), atoi(m[2]), atoi(m[1]))
		}
	case 2, 3:
		year := now.Year()
		if len(words) == 3 {
			if !yearNumberRe.MatchString(words[2]) {
				break
			}
			year = atoi(words[2])
		}
		for _, order := range [][2]string{{words[0], words[1]}, {words[1], words[0]}} {
			month, found := monthNames[strings.ToLower(order[0])]
			if m := dayNumberRe.FindStringSubmatch(order[1]); found && m != nil {
				return calendar(year, int(month), atoi(m[1]))
			}
		}
	}
	return time.Time{}, nil, false
}

// reading is the best way to use every word outside the subject.
type reading struct {
	quantity  *part // the length or the time range
	start     *part
	date      *part
	unknown   []string
	afterHour bool // the only unknown word is a number right after "1h"
}

// read uses the words outside words[from:to] so that as few as possible are
// left over, then with as few unusable dates as possible. No part reaches
// across the subject. Ties go to the words further left.
func read(words []string, parts [][]part, from, to int) reading {
	type state struct {
		at                    int
		hasLength, hasRange   bool
		hasStartTime, hasDate bool
	}
	type cost struct{ unknown, badDates, noQuantity int }
	less := func(a, b cost) bool {
		return cmp.Or(cmp.Compare(a.unknown, b.unknown), cmp.Compare(a.badDates, b.badDates),
			cmp.Compare(a.noQuantity, b.noQuantity)) < 0
	}
	// take reports whether p may still be used in s.
	take := func(s state, p part) (state, bool) {
		s.at += p.words
		switch p.kind {
		case lengthPart:
			ok := !s.hasLength && !s.hasRange
			s.hasLength = true
			return s, ok
		case rangePart:
			ok := !s.hasLength && !s.hasRange && !s.hasStartTime
			s.hasRange = true
			return s, ok
		case startPart:
			ok := !s.hasStartTime && !s.hasRange
			s.hasStartTime = true
			return s, ok
		case datePart:
			ok := !s.hasDate
			s.hasDate = true
			return s, ok
		}
		return s, true
	}

	type choice struct {
		cost cost
		part *part // nil: the word is unknown
		next state
	}
	memo := map[state]choice{}
	var solve func(state) choice
	solve = func(s state) choice {
		if s.at == from {
			s.at = to
		}
		if s.at >= len(words) {
			var c cost
			if !s.hasLength && !s.hasRange {
				c.noQuantity = 1
			}
			return choice{cost: c}
		}
		if done, ok := memo[s]; ok {
			return done
		}
		end := len(words)
		if s.at < from {
			end = from
		}

		skip := s
		skip.at++
		best := choice{cost: solve(skip).cost, next: skip}
		best.cost.unknown++
		found := false
		for i := range parts[s.at] {
			p := &parts[s.at][i]
			next, ok := take(s, *p)
			if !ok || next.at > end {
				continue
			}
			c := solve(next).cost
			if p.problem != nil {
				c.badDates++
			}
			// Using a word beats leaving it over at the same cost.
			if less(c, best.cost) || (!found && !less(best.cost, c)) {
				best = choice{cost: c, part: p, next: next}
				found = true
			}
		}
		memo[s] = best
		return best
	}

	var r reading
	var unknownAt []int
	hoursEnd := -1
	for s := (state{}); ; {
		if s.at == from {
			s.at = to
		}
		if s.at >= len(words) {
			break
		}
		c := solve(s)
		if c.part == nil {
			r.unknown = append(r.unknown, words[s.at])
			unknownAt = append(unknownAt, s.at)
		} else {
			switch c.part.kind {
			case lengthPart, rangePart:
				r.quantity = c.part
				if c.part.hoursOnly {
					hoursEnd = c.next.at
				}
			case startPart:
				r.start = c.part
			case datePart:
				r.date = c.part
			}
		}
		s = c.next
	}
	if len(unknownAt) == 1 && unknownAt[0] == hoursEnd {
		_, err := strconv.Atoi(r.unknown[0])
		r.afterHour = err == nil
	}
	return r
}

func (r reading) understood() bool {
	return r.quantity != nil && len(r.unknown) == 0 && (r.date == nil || r.date.problem == nil)
}

// err says what is wrong with a reading that is not understood.
func (r reading) err(now time.Time) error {
	if r.date != nil && r.date.problem != nil {
		return r.date.problem
	}
	// A second date is left over; an impossible one is still a date error.
	for _, w := range r.unknown {
		if _, problem, ok := dateOf([]string{w}, now); ok && problem != nil && dateTokenRe.MatchString(w) {
			return problem
		}
	}
	switch {
	case r.afterHour:
		return fmt.Errorf("I don't understand \"%s\". Write 1h30 or 1h 30m.", r.unknown[0])
	case len(r.unknown) > 0:
		return unknownError(r.unknown)
	}
	return errCouldNotParse
}

// session places an understood reading in time and checks the limits, so that
// the server never has to refuse it.
func (r reading) session(habit common.Habit, now time.Time, had int) (ParsedSession, error) {
	q := r.quantity
	if q.unclear {
		return ParsedSession{}, errWhichHalf
	}
	// The text to edit holds whole minutes (see editPrefill).
	tooLong := func(secs float64) bool {
		return secs > maxSessionSecs && secs != float64(had) && secs != float64(had/60*60)
	}
	if q.kind == lengthPart && (q.secs < 1 || tooLong(q.secs)) {
		return ParsedSession{}, errLength
	}
	today := dateIn(now)
	at := func(day time.Time, t parsedTime) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), t.hour, t.min, 0, 0, time.Local)
	}
	// place puts the session on a day.
	place := func(day time.Time) (start, end time.Time) {
		switch {
		case q.kind == rangePart:
			start, end = at(day, q.from), at(day, q.to)
			if !end.After(start) { // across midnight, e.g. 23:36-0:09
				end = at(day.AddDate(0, 0, 1), q.to)
			}
			return start, end
		case r.start != nil:
			start = at(day, r.start.from)
			return start, start.Add(time.Duration(int(q.secs)) * time.Second)
		}
		// A length alone ends now, or at noon on another day.
		end = now
		if !day.Equal(today) {
			end = at(day, parsedTime{12, 0})
		}
		return end.Add(-time.Duration(int(q.secs)) * time.Second), end
	}

	day := today
	if r.date != nil {
		day = r.date.day
	}
	start, end := place(day)
	latest := now.Add(futureGrace)
	// Just after midnight, a time with no date can only mean last evening.
	if r.date == nil && now.Hour() < 4 && end.After(latest) {
		start, end = place(today.AddDate(0, 0, -1))
	}

	secs := int(end.Sub(start) / time.Second)
	switch {
	case secs < 1 || tooLong(float64(secs)):
		return ParsedSession{}, errLength
	case end.After(latest):
		return ParsedSession{}, errFuture
	case start.Before(time.Date(2020, 1, 1, 0, 0, 0, 0, time.Local)):
		return ParsedSession{}, errTooOld
	}
	return ParsedSession{
		DurationSecs: secs,
		HabitID:      habit.ID,
		HabitName:    habit.Name,
		StartTime:    start,
		EndTime:      end,
		Placed:       q.kind == lengthPart && r.start == nil,
	}, nil
}

// habitError is for a text that names no habit, or one that fits several.
func habitError(unknown []string, habits []common.Habit) error {
	names := make([]string, len(habits))
	for i, h := range habits {
		names[i] = h.Name
	}
	if len(unknown) == 0 {
		return fmt.Errorf("no habit specified. Available: %s", strings.Join(names, ", "))
	}
	return fmt.Errorf("no habit %q. Available: %s", unknown[0], strings.Join(names, ", "))
}

type parsedTime struct {
	hour int
	min  int
}

// parseTimeOfDay parses flexible time formats into hour and minute.
func parseTimeOfDay(s string) (parsedTime, error) {
	s = strings.TrimSpace(strings.ToLower(s))

	// Normalize spaces: "1:30 pm" → "1:30pm"
	s = strings.ReplaceAll(s, " am", "am")
	s = strings.ReplaceAll(s, " pm", "pm")
	s = strings.TrimSpace(s)

	// Try 12-hour with minutes: "1:30pm"
	if t, err := time.Parse("3:04pm", s); err == nil {
		return parsedTime{t.Hour(), t.Minute()}, nil
	}
	// Try 12-hour no minutes: "1pm"
	if t, err := time.Parse("3pm", s); err == nil {
		return parsedTime{t.Hour(), 0}, nil
	}
	// Try 24-hour: "13:00"
	if t, err := time.Parse("15:04", s); err == nil {
		return parsedTime{t.Hour(), t.Minute()}, nil
	}
	// Try bare number as hour: "13"
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 23 {
		return parsedTime{n, 0}, nil
	}

	return parsedTime{}, fmt.Errorf("cannot parse time %q", s)
}

// matchHabit finds a habit by case-insensitive exact or prefix match.
func matchHabit(name string, habits []common.Habit) (common.Habit, error) {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return common.Habit{}, fmt.Errorf("empty habit name")
	}

	// Exact match first
	for _, h := range habits {
		if strings.ToLower(h.Name) == lower {
			return h, nil
		}
	}

	// Prefix match
	var matches []common.Habit
	for _, h := range habits {
		if strings.HasPrefix(strings.ToLower(h.Name), lower) {
			matches = append(matches, h)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		names := make([]string, len(matches))
		for i, m := range matches {
			names[i] = m.Name
		}
		return common.Habit{}, fmt.Errorf("ambiguous: %q matches %s", name, strings.Join(names, ", "))
	}

	names := make([]string, len(habits))
	for i, h := range habits {
		names[i] = h.Name
	}
	return common.Habit{}, fmt.Errorf("no habit %q. Available: %s", name, strings.Join(names, ", "))
}

// resolveDate turns a date expression into its day, seen from now.
// Supports: "", "yesterday", "monday", "01/04/2026", "2026-04-01", "1/4",
// "april 1", "1 april 2025".
func resolveDate(s string, now time.Time) (time.Time, error) {
	now = now.Local()
	words := strings.Fields(s)
	if len(words) == 0 {
		words = []string{"today"}
	}
	day, problem, ok := dateOf(words, now)
	if !ok {
		return time.Time{}, unknownError(words)
	}
	if problem != nil {
		return time.Time{}, problem
	}
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local), nil
}
