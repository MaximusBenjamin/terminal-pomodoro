package stats

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// week counts the weeks since the first day with hours, that one included.
func (d *data) week() int {
	if d.from.IsZero() {
		return 0
	}
	return int(monday(d.today).Sub(monday(d.from)).Hours()/168) + 1
}

func (d *data) ago(day time.Time) int { return int(d.today.Sub(day).Hours() / 24) }

func (d *data) span(from time.Time, n int) (sum float64) {
	for i := range n {
		sum += d.days[from.AddDate(0, 0, i).Format(dayKey)]
	}
	return sum
}

// bySubject is the hours of each subject from one day up to another. Told,
// that is known of this week only, as a whole.
func (d *data) bySubject(from, to time.Time) []float64 {
	hours := make([]float64, len(d.subjects))
	if d.told && from.Equal(monday(d.today)) {
		for i, s := range d.subjects {
			hours[i] = s.week
		}
	}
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

// usualWeeks is the average of the last four full weeks, by subject.
func (d *data) usualWeeks() []float64 {
	end := monday(d.today)
	hours := d.bySubject(end.AddDate(0, 0, -28), end)
	for i := range hours {
		hours[i] /= 4
	}
	return hours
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
		return d.whose + " best day yet"
	}
	var same []float64
	for i := 1; i <= 8; i++ {
		if day := d.today.AddDate(0, 0, -7*i); !day.Before(d.from) {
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

// totalLine is the way to the next milestone.
func (d *data) totalLine() string {
	// The sum of the sessions is a hair off a whole number.
	sum := float64(seconds(d.total)) / 3600
	for _, mark := range []float64{100, 1000, 2000, 5000, 10000} {
		if sum >= mark {
			continue
		}
		left := float64(seconds(mark-sum)) / 3600
		if left < 1 {
			return hm(max(left, 1.0/60)) + " until " + whole(mark)
		}
		return whole(math.Ceil(left)) + " until " + whole(mark)
	}
	return ""
}

func (d *data) streakLine() string {
	s, studied := d.streak, d.todayCounts
	switch {
	case s.CurrentStreak == 0:
		return ""
	case (studied || d.told) && s.CurrentStreak >= 7 && s.CurrentStreak == d.longest:
		return d.whose + " longest yet"
	case studied || d.told:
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
	for m := monday(d.from); m.Before(from); m = m.AddDate(0, 0, 7) {
		best = max(best, d.span(m, 7))
	}
	if d.week() > 4 && sum > best {
		return d.whose + " best week yet"
	}
	last := from.AddDate(0, 0, -7)
	if d.told {
		if before := d.span(last, 7); before > 0 {
			return "last week " + hm(before)
		}
		return ""
	}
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
func (d *data) yearSpan() (first, last time.Time) {
	month := time.Date(d.today.Year(), d.today.Month(), 1, 0, 0, 0, 0, time.UTC)
	first = month.AddDate(0, -11, 0)
	last = first.AddDate(1, 0, -1)
	if last.After(d.today) {
		last = d.today
	}
	return first, last
}

// records are the best day, the best week and the longest streak of all time;
// of equals, the newest. Weeks start on Monday.
func (d *data) records() []fig {
	var day, week time.Time
	var dayHours, weekHours float64
	for t := monday(d.from); !t.After(d.today); t = t.AddDate(0, 0, 1) {
		if h := d.days[t.Format(dayKey)]; h > 0 && seconds(h) >= seconds(dayHours) {
			day, dayHours = t, h
		}
		if t.Weekday() == time.Monday {
			if h := d.span(t, 7); h > 0 && seconds(h) >= seconds(weekHours) {
				week, weekHours = t, h
			}
		}
	}
	date := func(t time.Time) string {
		if t.Year() != d.today.Year() {
			return t.Format("2 Jan 2006")
		}
		return t.Format("2 Jan")
	}

	bestDay := day.Format("2 Jan 2006")
	if day.Equal(d.today) {
		bestDay = "today"
	}

	number := hm(weekHours)
	if weekHours >= 10 {
		number = whole(math.Floor(weekHours + 1e-6))
	}
	bestWeek := "this week"
	if !week.Equal(monday(d.today)) {
		// What is left comes from the numbers as shown, so that they add up,
		// and is never nothing.
		unit, show := 1.0/60, hm
		best, now := math.Round(weekHours*60), math.Round(d.span(monday(d.today), 7)*60)
		if weekHours >= 10 {
			unit, show = 1, whole
			best, now = math.Floor(weekHours+1e-6), math.Floor(d.span(monday(d.today), 7)+1e-6)
		}
		now = min(now, best-1)
		bestWeek = "week of " + date(week) + "\nthis week " + show(now*unit) + ", " + show((best-now)*unit) + " to go"
	}

	run := ""
	switch from, to := d.runFrom, d.runTo; {
	case d.longest == 0 || d.told:
	case to.IsZero() && from.Format(dayKey) == d.today.Format(dayKey):
		run = "now"
	case to.IsZero():
		run = date(from) + " to now"
	case from.Equal(to):
		run = date(from)
	case from.Year() == to.Year():
		run = from.Format("2 Jan") + " to " + date(to)
	default:
		run = date(from) + " to " + date(to)
	}

	return []fig{
		{"Best day", hm(dayHours), bestDay},
		{"Best week", number, bestWeek},
		{"Longest streak", fmt.Sprintf("%dd", d.longest), run},
	}
}

// seconds is hours in whole seconds, so that equal times added up in other
// steps still tie.
func seconds(h float64) int { return int(math.Round(h * 3600)) }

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
