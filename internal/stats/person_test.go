package stats

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// asTold is what user_profile() sends about sessions: sums rounded to
// hundredths of an hour, by day and by subject.
func asTold(ss []api.SessionWithHabit, habits []common.Habit, minMinutes, leeway int, now time.Time) api.UserProfile {
	m := buildMine(ss, habits, minMinutes, leeway, now)
	round := func(h float64) float64 { return math.Round(h*100) / 100 }
	p := api.UserProfile{DisplayName: "Mei", TodayKey: dayOf(now), TotalHours: round(m.total), JoinedAt: now.AddDate(0, -2, 0),
		CurrentStreak: m.streak.CurrentStreak, BestStreak: m.longest, Days: map[string]float64{}}
	for k, h := range m.days {
		p.Days[k] = round(h)
	}
	week := monday(m.today).Format(dayKey)
	at := map[string]int{}
	for _, s := range ss {
		k := dayOf(s.StartTime)
		i, ok := at[s.HabitName+s.HabitColor]
		if !ok {
			i = len(p.Subjects)
			at[s.HabitName+s.HabitColor] = i
			active := slices.ContainsFunc(habits, func(h common.Habit) bool { return h.ID == s.HabitID })
			p.Subjects = append(p.Subjects, api.ProfileSubject{Name: s.HabitName, Color: s.HabitColor, Archived: !active})
		}
		sub, h := &p.Subjects[i], float64(s.ActualSecs)/3600
		sub.Hours += h
		if k >= week {
			sub.WeekHours += h
		}
		sub.LastDay = max(sub.LastDay, k)
	}
	for i := range p.Subjects {
		p.Subjects[i].Hours, p.Subjects[i].WeekHours = round(p.Subjects[i].Hours), round(p.Subjects[i].WeekHours)
	}
	return p
}

// somebody is the pages of a person in w by h.
func somebody(p api.UserProfile, now time.Time, w, h int) Pages {
	var m Pages
	m.Show(Person{UserProfile: p, Keys: [][2]string{{"esc", "back"}, {"[ ]", "person"}, {"p", "you"}}}, Pages{}, now, w, h)
	return m
}

func onDark(m Pages, st style) *canvas {
	return m.draw(newPalette(hex("#0d1117"), hex("#e6edf3"), termenv.TrueColor), st)
}

// The rule over many histories: whatever the server tells is the same on the
// Board as in that person's own Stats.
func TestAPersonHasTheNumbersOfTheirStats(t *testing.T) {
	for seed := range int64(1500) {
		r := rand.New(rand.NewSource(seed))
		n := 1 + r.Intn(6)
		var habits []common.Habit
		for i := range n {
			if i == 0 || r.Intn(4) > 0 { // else archived
				habits = append(habits, common.Habit{ID: i, Name: fmt.Sprint("s", i), Color: common.SubjectColors[i], CountsForStreak: true})
			}
		}
		var ss []api.SessionWithHabit
		often := r.Float64()
		for ago := range r.Intn(420) {
			for range 3 {
				if i := r.Intn(n); r.Float64() < often {
					// Three minutes are a twentieth of an hour: nothing is lost in rounding.
					ss = append(ss, api.SessionWithHabit{HabitID: i, HabitName: fmt.Sprint("s", i), HabitColor: common.SubjectColors[i],
						StartTime: at(ago, 5+r.Intn(12)), ActualSecs: 180 * (1 + r.Intn(40))})
				}
			}
		}
		own := newData(buildMine(ss, habits, 30, 1, statsNow), ss, habits, statsNow)
		told := toldData(asTold(ss, habits, 30, 1, statsNow), statsNow)
		is := func(what string, got, want any) {
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("seed %d: %s %v, want %v", seed, what, got, want)
			}
		}
		today := own.today.Format(dayKey)
		is("first day", told.from, own.from)
		is("weeks", told.week(), own.week())
		is("today", common.Hours(told.days[today]), common.Hours(own.days[today]))
		is("all time", common.Hours(told.total), common.Hours(own.total))
		is("milestone", told.totalLine(), own.totalLine())
		is("streak", told.streak.CurrentStreak, own.streak.CurrentStreak)
		if own.from.IsZero() {
			continue
		}
		is("pages", told.visible(), own.visible())
		a, b := told.records(), own.records()
		is("best day and week", a[:2], b[:2])
		is("longest streak", a[2].number, b[2].number)
		for back := range own.week() {
			from := monday(own.today).AddDate(0, 0, -7*back)
			is("week", common.Hours(told.span(from, 7)), common.Hours(own.span(from, 7)))
		}
		for day := own.from; !day.After(own.today); day = day.AddDate(0, 0, 1) {
			k := day.Format(dayKey)
			is("heat of "+k, tone(told.days[k]), tone(own.days[k]))
		}
		// Your list has the subjects without hours too.
		lines := func(d *data) (out []string) {
			week := d.bySubject(monday(d.today), d.today.AddDate(0, 0, 1))
			for i, s := range d.subjects {
				if s.all > 0 {
					out = append(out, fmt.Sprint(s.name, s.color, s.archived, common.Hours(s.all), common.Hours(week[i]), s.last))
				}
			}
			return out
		}
		is("subjects", lines(told), lines(own))
	}
}

// What only the person knows is not there: no column, sentence or box for it,
// nor what Stats says to you.
func TestAPersonsPagesLeaveOutWhatIsNotKnown(t *testing.T) {
	ss, habits := history(475, 6)
	p := asTold(ss, habits, 30, 1, sampleToday)
	for _, size := range [][2]int{{74, 18}, {114, 29}, {194, 54}, {40, 20}} {
		for _, k := range []string{"1", "2", "3"} {
			m := somebody(p, sampleToday, size[0], size[1])
			m.Key(k)
			out := text(onDark(m, style{}))
			for _, s := range []string{"safe today", "keeps it", "by now", "your", "goal", "Start one"} {
				if strings.Contains(out, s) {
					t.Errorf("%v, page %s shows %q:\n%s", size, k, s, out)
				}
			}
			if k == "3" && strings.Contains(out, "usual week") {
				t.Errorf("%v: a usual week by subject is not known:\n%s", size, out)
			}
			if !strings.Contains(out, "Mei   joined Oct 2026") || !strings.Contains(out, "esc back") {
				t.Errorf("%v, page %s: who it is or the way back is missing:\n%s", size, k, out)
			}
		}
	}
	m := somebody(api.UserProfile{DisplayName: "Mei", TodayKey: "2026-12-19"}, sampleToday, 114, 29)
	for _, k := range []string{"1", "3"} {
		m.Key(k)
		if out := text(onDark(m, style{})); !strings.Contains(out, "No sessions yet.") || strings.Contains(out, "0h") || strings.Contains(out, "0d") {
			t.Errorf("without a session, page %s:\n%s", k, out)
		}
	}
}

// The days of the week are drawn as one bar each, and its subjects are named
// without a colour that is not in the bars.
func TestAPersonsWeek(t *testing.T) {
	ss, habits := history(475, 3)
	m := somebody(asTold(ss, habits, 30, 1, sampleToday), sampleToday, 114, 50)
	out := text(onDark(m, style{}))
	week := m.data.bySubject(monday(m.data.today), m.data.today.AddDate(0, 0, 1))
	for i, s := range m.data.subjects {
		if week[i] > 0 && !strings.Contains(out, string([]rune(s.name)[:4])) {
			t.Errorf("%s is missing:\n%s", s.name, out)
		}
	}
	m.Key("left")
	if out := text(onDark(m, style{})); strings.Contains(out, "●") || !strings.Contains(out, common.Hours(m.data.span(monday(m.data.today).AddDate(0, 0, -7), 7))) {
		t.Errorf("last week has its hours, and no subjects:\n%s", out)
	}
}

func TestARunningTimerCounts(t *testing.T) {
	since, paused := statsNow.Add(-80*time.Minute), 600
	p := api.UserProfile{DisplayName: "Mei", TodayKey: "2026-12-16", TotalHours: 10, Days: map[string]float64{"2026-12-10": 9, "2026-12-16": 1},
		Subjects:      []api.ProfileSubject{{Name: "Maths", Color: "#ff9e64", Hours: 10, WeekHours: 1, LastDay: "2026-12-16"}},
		StudyingSince: &since, StudyingSubject: "maths", StudyingColor: "#ff9e64"}
	d := toldData(p, statsNow)
	if got := []string{common.Hours(d.days["2026-12-16"]), common.Hours(d.total), common.Hours(d.subjects[0].all), common.Hours(d.subjects[0].week)}; !slices.Equal(got, []string{"2.3h", "11.3h", "11.3h", "2.3h"}) || len(d.subjects) != 1 {
		t.Errorf("counted in: %v, subjects %+v", got, d.subjects)
	}
	if p.Days["2026-12-16"] != 1 || p.Subjects[0].Hours != 10 {
		t.Error("the read profile changed")
	}
	p.StudyingSubject = "Latin"
	if d := toldData(p, statsNow); len(d.subjects) != 2 || d.subjects[1].name != "Latin" || common.Hours(d.subjects[1].week) != "1.3h" {
		t.Errorf("a first session of a subject: %+v", d.subjects)
	}
	if out := text(onDark(somebody(p, statsNow, 74, 18), style{})); !strings.Contains(out, "● studying Latin · 1.3h") {
		t.Errorf("studying now:\n%s", out)
	}
	p.StudyingSince, p.PausedSeconds, p.PausedSubject = nil, &paused, "Maths"
	if out := text(onDark(somebody(p, statsNow, 74, 18), style{})); !strings.Contains(out, "❚❚ paused Maths · 0.2h") || common.Hours(toldData(p, statsNow).total) != "10.0h" {
		t.Errorf("paused, and not counted:\n%s", out)
	}
}

// Nothing leaves the window or stands over something else, whatever a person
// is called, has studied or is doing, and who it is stays in view.
func TestAPersonFitsEverySize(t *testing.T) {
	year, habits := history(475, 8)
	since, paused := sampleToday.Add(-119*time.Minute), 7200
	people := map[string]api.UserProfile{
		"nothing": {TodayKey: "2026-12-19"},
		"one":     asTold(year[len(year)-1:], habits, 0, 0, sampleToday),
		"year":    asTold(year, habits, 30, 1, sampleToday),
		"gap":     {TodayKey: "2026-12-19", TotalHours: 3, Days: map[string]float64{"2024-02-29": 1, "2025-06-01": 2}},
	}
	many := people["year"]
	many.Subjects = nil
	for i := range 100 {
		many.Subjects = append(many.Subjects, api.ProfileSubject{Name: fmt.Sprintf("%s %d", madeUpNames[i%8], i), Color: []string{"#000000", "#0d1117", "nonsense", ""}[i%4],
			Hours: float64(100 - i), WeekHours: float64(i % 3), Archived: i%7 == 0, LastDay: "2026-12-01"})
	}
	people["100 subjects"] = many
	for what, p := range people {
		for _, name := range []string{"Mei", strings.Repeat("Maximiliana ", 9), strings.Repeat("数学を勉強する", 5), "👩‍👩‍👧‍👦🇳🇱👍🏽 Zoë", "\x1b[31mred\x07"} {
			for state := range 3 {
				p := p
				p.DisplayName, p.JoinedAt, p.IsMe = name, sampleToday, state == 2
				switch state {
				case 1:
					p.StudyingSince, p.StudyingSubject, p.StudyingColor = &since, name, "#000000"
				case 2:
					p.PausedSeconds, p.PausedSubject = &paused, name
				}
				for _, size := range [][2]int{{74, 18}, {114, 29}, {194, 54}, {73, 18}, {54, 24}, {34, 14}, {20, 6}, {74, 9}, {300, 90}} {
					for _, blocks := range []bool{false, true} {
						m := somebody(p, sampleToday, size[0], size[1])
						for _, k := range []string{"1", "2", "3", "G", "j", "j", "ctrl+d", "left"} {
							m.Key(k)
							c := onDark(m, style{blocks: blocks})
							out := c.render(termenv.TrueColor)
							lines := strings.Split(ansi.Strip(out), "\n")
							bad := ""
							switch {
							case len(c.faults) > 0:
								bad = c.faults[0]
							case len(lines) != size[1]:
								bad = fmt.Sprint(len(lines), " lines")
							case strings.Contains(out, "\x1b[31mred"):
								bad = "an escape sequence of somebody else"
							case size[0] >= 34 && !strings.Contains(strings.Join(lines[:len(m.head)], ""), "joined Dec 2026"):
								bad = "no joined"
							case size[0] >= 34 && state > 0 && !strings.Contains(strings.Join(lines[:len(m.head)], ""), []string{"", "studying", "paused"}[state]):
								bad = "not what they are doing"
							case !strings.Contains(lines[len(lines)-1], "esc back"):
								bad = "no way back"
							}
							for _, l := range lines {
								if ansi.StringWidth(l) != size[0] {
									bad = fmt.Sprintf("%q is %d wide", l, ansi.StringWidth(l))
								}
							}
							if bad != "" {
								t.Fatalf("%s, %q, state %d, %v, blocks %v, after %s: %s\n%s", what, name, state, size, blocks, k, bad, strings.Join(lines, "\n"))
							}
						}
					}
				}
			}
		}
	}
}

// Your own row on the Board is your Stats: only the line with the page names
// and the one with the keys say more.
func TestYourOwnRowIsYourStats(t *testing.T) {
	ss, habits := history(475, 6)
	for _, size := range [][2]int{{74, 18}, {114, 29}, {194, 54}} {
		mine := statsOf(size[0], size[1], ss, habits)
		mine.SetRunning([]api.NewSession{{HabitID: habits[0].ID, Start: time.Now().Add(-25 * time.Minute), ActualSeconds: 1500}})
		p := api.UserProfile{DisplayName: "Alex", IsMe: true, TotalHours: 1, JoinedAt: time.Now()}
		var board Pages
		board.Show(Person{UserProfile: p, Keys: [][2]string{{"esc", "back"}}}, mine.Pages, time.Now(), size[0], size[1])
		for _, k := range []string{"1", "left", "2", "3", "G"} {
			mine.Key(k)
			board.Key(k)
			a, b := strings.Split(text(onDark(mine.Pages, style{})), "\n"), strings.Split(text(onDark(board, style{})), "\n")
			if len(a) != len(b) || !strings.Contains(b[0], "Alex (you)") || !slices.Equal(a[1:size[1]-1], b[1:size[1]-1]) {
				t.Errorf("%v after %s:\n%s\n%s", size, k, strings.Join(a, "\n"), strings.Join(b, "\n"))
			}
		}
	}
}
