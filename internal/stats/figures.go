package stats

import (
	"fmt"
	"math"
	"sort"
	"time"
)

func (d *data) first() time.Time { return d.sessions[0].day }

// week counts the weeks since the first session, that one included.
func (d *data) week() int {
	if len(d.sessions) == 0 {
		return 0
	}
	return int(monday(d.today).Sub(monday(d.first())).Hours()/168) + 1
}

func (d *data) ago(day time.Time) int { return int(d.today.Sub(day).Hours() / 24) }

func (d *data) span(from time.Time, n int) (sum float64) {
	for i := range n {
		sum += d.days[from.AddDate(0, 0, i).Format(dayKey)]
	}
	return sum
}

func (d *data) studied(from time.Time, n int) (days int) {
	for i := range n {
		if d.days[from.AddDate(0, 0, i).Format(dayKey)] > 0 {
			days++
		}
	}
	return days
}

// bySubject is the hours of each subject from one day up to another.
func (d *data) bySubject(from, to time.Time) []float64 {
	hours := make([]float64, len(d.subjects))
	for _, s := range d.sessions {
		if !s.day.Before(from) && s.day.Before(to) {
			hours[s.subject] += s.hours
		}
	}
	return hours
}

// bySize is the subjects studied between two days: most hours then, then most
// all time, then by name.
func (d *data) bySize(from, to time.Time) (list []int, hours []float64) {
	hours = d.bySubject(from, to)
	for i, h := range hours {
		if h > 0 {
			list = append(list, i)
		}
	}
	// d.subjects are in the order of all time and name already.
	sort.SliceStable(list, func(a, b int) bool { return seconds(hours[list[a]]) > seconds(hours[list[b]]) })
	return list, hours
}

// weekBars is the week from a Monday: its subjects as bySize has them, their
// hours, and every day's hours of them in that order.
func (d *data) weekBars(from time.Time) (list []int, hours []float64, days [7][]float64) {
	list, hours = d.bySize(from, from.AddDate(0, 0, 7))
	for i := range days {
		day := from.AddDate(0, 0, i)
		all := d.bySubject(day, day.AddDate(0, 0, 1))
		for _, s := range list {
			days[i] = append(days[i], all[s])
		}
	}
	return list, hours, days
}

// usualWeek is the average of the last four full weeks, of one subject or,
// for -1, of all.
func (d *data) usualWeek(subject int) (sum float64) {
	end := monday(d.today)
	for i, h := range d.bySubject(end.AddDate(0, 0, -28), end) {
		if subject < 0 || i == subject {
			sum += h / 4
		}
	}
	return sum
}

func (d *data) todayLine() string {
	today := d.today.Format(dayKey)
	h, best, before := d.days[today], 0.0, 0
	if h == 0 {
		return ""
	}
	for k, v := range d.days {
		if k != today && v > 0 {
			best = max(best, v)
			before++
		}
	}
	if h > best && before >= 14 {
		return "your best day yet"
	}
	var same []float64
	for i := 1; i <= 8; i++ {
		if day := d.today.AddDate(0, 0, -7*i); !day.Before(d.first()) {
			same = append(same, d.days[day.Format(dayKey)])
		}
	}
	if len(same) < 4 {
		return ""
	}
	sort.Float64s(same)
	n := len(same)
	usual := (same[(n-1)/2] + same[n/2]) / 2
	if usual < 5.0/60 {
		return "" // nothing to compare with
	}
	over := h - usual
	switch day := d.today.Format("Monday"); {
	case over > 5.0/60:
		return hm(over) + " over a usual " + day
	case over >= -5.0/60:
		return "a usual " + day
	}
	return ""
}

func (d *data) totalLine() string {
	// The sum of the sessions is a hair off a whole number.
	sum := float64(seconds(d.total)) / 3600
	if sum < 10 {
		return ""
	}
	mark := math.Floor(sum/100)*100 + 100
	for _, m := range []float64{50, 25} {
		if sum < m {
			mark = m
		}
	}
	left := float64(seconds(mark-sum)) / 3600
	if left < 1 {
		return hm(max(left, 1.0/60)) + " until " + whole(mark)
	}
	return fmt.Sprintf("%.0fh until %s", math.Ceil(left), whole(mark))
}

func (d *data) streakLine() string {
	s, studied := d.streak, d.todayCounts
	switch {
	case s.CurrentStreak == 0:
		return ""
	case studied && s.CurrentStreak >= 7 && s.CurrentStreak == d.longest:
		return "your longest yet"
	case studied:
		return ""
	case s.LeewayRemaining > 0:
		return "safe today"
	case d.clock >= 14: // from 18:00
		return "study today keeps it"
	}
	return ""
}

func (d *data) weekLine() string {
	from := monday(d.today)
	sum := d.span(from, 7)
	if d.week() < 2 || sum == 0 {
		return ""
	}
	best := 0.0
	for m := monday(d.first()); m.Before(from); m = m.AddDate(0, 0, 7) {
		best = max(best, d.span(m, 7))
	}
	if d.week() > 4 && sum > best {
		return "your best week yet"
	}
	last := from.AddDate(0, 0, -7)
	sameDay := d.today.AddDate(0, 0, -7)
	byNow := 0.0
	for _, s := range d.sessions {
		if !s.day.Before(last) && (s.day.Before(sameDay) || s.day.Equal(sameDay) && s.end <= d.clock) {
			byNow += s.hours
		}
	}
	switch ahead := sum - byNow; {
	case ahead > .25:
		return hm(ahead) + " more than last week by now"
	case ahead >= -.25:
		return "same as last week by now"
	}
	return "last week " + hm(d.span(last, 7))
}

// yearSpan is twelve whole months, the last one up to today.
func (d *data) yearSpan(back int) (first, last time.Time) {
	month := time.Date(d.today.Year(), d.today.Month(), 1, 0, 0, 0, 0, time.UTC)
	first = month.AddDate(-back, -11, 0)
	last = first.AddDate(1, 0, -1)
	if last.After(d.today) {
		last = d.today
	}
	return first, last
}

func (d *data) yearsBack() int {
	n := 0
	for first, _ := d.yearSpan(n); first.After(d.first()); first, _ = d.yearSpan(n) {
		n++
	}
	return n
}

type record struct{ name, number, when string }

func (d *data) records() []record {
	var day, week, month struct {
		h    float64
		from time.Time
	}
	for t := monday(d.first()); !t.After(d.today); t = t.AddDate(0, 0, 1) {
		if h := d.days[t.Format(dayKey)]; h > day.h {
			day.h, day.from = h, t
		}
		if h := d.span(t, 7); t.Weekday() == time.Monday && h > week.h {
			week.h, week.from = h, t
		}
	}
	for t := d.first().AddDate(0, 0, 1-d.first().Day()); !t.After(d.today); t = t.AddDate(0, 1, 0) {
		if h := d.span(t, t.AddDate(0, 1, -1).Day()); h > month.h {
			month.h, month.from = h, t
		}
	}
	when := func(t time.Time, layout string) string {
		if t.Year() != d.today.Year() {
			layout += " 2006"
		}
		return t.Format(layout)
	}
	return []record{
		{"Best day", hm(day.h), when(day.from, "2 Jan")},
		{"Best week", whole(week.h), when(week.from, "2 Jan")},
		{"Best month", whole(month.h), when(month.from, "Jan")},
		{"Longest streak", fmt.Sprintf("%dd", d.longest), ""},
	}
}

// seconds is hours in whole seconds, so that equal times added up in other
// steps still tie.
func seconds(h float64) int { return int(math.Round(h * 3600)) }

func dayCount(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

func hm(h float64) string {
	m := int(math.Round(h * 60))
	if m < 60 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

// total leaves out the minutes from 100 hours on. Never rounded up: a mark is
// only shown once it is reached.
func total(h float64) string {
	if h < 100 {
		return hm(h)
	}
	return whole(math.Floor(h + 1e-6))
}

func whole(h float64) string {
	n := int(math.Round(h))
	if n < 1000 {
		return fmt.Sprintf("%dh", n)
	}
	return fmt.Sprintf("%d,%03dh", n/1000, n%1000)
}
