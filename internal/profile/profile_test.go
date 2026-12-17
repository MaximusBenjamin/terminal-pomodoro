package profile

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/charmbracelet/lipgloss"
)

// 2026-12-16 is a Wednesday.
var now = time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)

func tp(t time.Time) *time.Time { return &t }

func sample() api.UserProfile {
	days := map[string]float64{}
	d := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	for i := 0; d.Before(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)); i, d = i+1, d.AddDate(0, 0, 1) {
		if i%3 != 0 {
			days[d.Format(DayKey)] = float64(i%5) * 0.7
		}
	}
	byHour := make([]float64, 24)
	byHour[21], byHour[22], byHour[23] = 40, 50, 30
	byHour[9] = 5
	return api.UserProfile{
		UserID: "u1", DisplayName: "Mei", TodayKey: "2026-12-16", JoinedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		TotalHours: 125, SessionCount: 210, DaysStudied: 180, FirstDay: "2026-03-03",
		CurrentStreak: 5, BestStreak: 31, BestDay: &api.ProfileDay{Day: "2026-09-10", Hours: 5.8},
		Days: days, ByHour: byHour,
		Subjects: []api.ProfileSubject{
			{Name: "algorithms", Color: "#ff9e64", Hours: 60, WeekHours: 3, MonthHours: 9},
			{Name: "linear algebra", Color: "#bb9af7", Hours: 40, MonthHours: 12},
			{Name: "a really long subject name for testing", Color: "nonsense", Hours: 20},
			{Name: "latin", Color: "#f7768e", Hours: 5, Archived: true},
		},
		Recent: []api.ProfileSession{
			{Subject: "algorithms", Color: "#ff9e64", Start: "2026-12-16T21:16", Day: "2026-12-16", Seconds: 3902},
			{Subject: "linear algebra", Color: "#bb9af7", Start: "2026-12-16T01:48", Day: "2026-12-15", Seconds: 6161},
			{Subject: "algorithms", Color: "#ff9e64", Start: "2026-12-01T09:00", Day: "2026-12-01", Seconds: 60},
		},
		StudyingSince: tp(now.Add(-80 * time.Minute)), StudyingSubject: "algorithms",
	}
}

func TestLevels(t *testing.T) {
	for _, c := range []struct {
		h     float64
		n     int
		title string
	}{{0, 1, "Novice"}, {4.9, 1, "Novice"}, {5, 2, "Novice"}, {50, 5, "Apprentice"}, {225, 10, "Scholar"}, {950, 20, "Master"}, {2175, 30, "Legend"}} {
		l := LevelFor(c.h)
		if l.N != c.n || l.Title != c.title {
			t.Errorf("LevelFor(%v) = %d %s, want %d %s", c.h, l.N, l.Title, c.n, c.title)
		}
		if c.h < l.From || c.h >= l.Next {
			t.Errorf("LevelFor(%v): %v not in [%v, %v)", c.h, c.h, l.From, l.Next)
		}
	}
	if p := LevelFor(10).Progress(10); p != 0.5 {
		t.Errorf("progress at 10h = %v, want 0.5 (level 2 is 5h to 15h)", p)
	}
}

func TestLiveTimeCountsInTotalAndToday(t *testing.T) {
	p := WithLive(sample(), now)
	if p.TotalHours < 126.33 || p.TotalHours > 126.34 {
		t.Errorf("total = %v, want 125 + 1h20m", p.TotalHours)
	}
	if s := sample(); p.Days["2026-12-16"]-s.Days["2026-12-16"] < 1.33 {
		t.Errorf("today did not get the running time")
	}
	if s := sample(); s.Days["2026-12-16"] == p.Days["2026-12-16"] || s.Subjects[0].Hours != 60 {
		t.Errorf("WithLive changed the original")
	}
	if got := p.Subjects[0].WeekHours; got < 4.33 || got > 4.34 {
		t.Errorf("algorithms this week = %v, want 3 + 1h20m running", got)
	}
}

func TestPeakAndBadges(t *testing.T) {
	p := sample()
	start, share, ok := Peak(p.ByHour)
	if !ok || start != 21 || share < 0.9 {
		t.Errorf("peak = %d %.2f %v, want 21:00, over 90%%", start, share, ok)
	}
	var names []string
	for _, b := range Badges(p, Today(p, now)) {
		names = append(names, b.Name)
	}
	got := strings.Join(names, ",")
	for _, want := range []string{"100h club", "30 days in a row", "5-hour day", "Night owl", "Polymath"} {
		if !strings.Contains(got, want) {
			t.Errorf("badges %q lack %q", got, want)
		}
	}
	if s, ok := TopSubject(p); !ok || s.Name != "linear algebra" {
		t.Errorf("top subject = %q, want linear algebra (most this month)", s.Name)
	}
}

func TestProfileFitsEverySize(t *testing.T) {
	for _, p := range []api.UserProfile{sample(), {DisplayName: "Lea", TodayKey: "2026-12-16"}} {
		for w := 30; w <= 200; w += 7 {
			for _, h := range []int{8, 18, 28, 39} {
				out, maxScroll := Render(Screen{Profile: p, Now: now, Width: w, Height: h, Hint: "esc back", Scroll: 1000})
				lines := strings.Split(out, "\n")
				if len(lines) != h {
					t.Fatalf("%dx%d: %d lines", w, h, len(lines))
				}
				for _, l := range lines {
					if lipgloss.Width(l) > w {
						t.Fatalf("%dx%d: line %q is %d wide", w, h, l, lipgloss.Width(l))
					}
				}
				if maxScroll < 0 {
					t.Fatalf("negative scroll")
				}
			}
		}
	}
}

func TestProfileShowsWhatTheWidgetShows(t *testing.T) {
	for _, w := range []int{72, 112, 162} {
		out, _ := Render(Screen{Profile: sample(), Now: now, Width: w, Height: 200, Hint: "esc back"})
		for _, s := range []string{"Mei", "Lv ", "all time", "today", "this week", "streak",
			"● studying algorithms · 1h 20m", "This week", "Mon", "Wed",
			"Subjects", "algorithms", "linear algebra", "Activity", "180 days studied",
			"Badges", "◇ 250h club", "Recent sessions", "their time", "1h 05m"} {
			if !strings.Contains(out, s) {
				t.Errorf("width %d: profile lacks %q:\n%s", w, s, out)
			}
		}
		for _, s := range []string{"When", "mostly", "21:00"} {
			if strings.Contains(out, s) {
				t.Errorf("width %d: the profile no longer shows when they study (%q):\n%s", w, s, out)
			}
		}
		if strings.Contains(strings.ToLower(out), "goal") {
			t.Errorf("width %d: a profile never shows a goal:\n%s", w, out)
		}
	}
}

func TestPausedAndEmptyProfiles(t *testing.T) {
	p := sample()
	p.StudyingSince = nil
	secs := 1500
	p.PausedSeconds, p.PausedSubject = &secs, "law"
	out, _ := Render(Screen{Profile: p, Now: now, Width: 100, Height: 60})
	if !strings.Contains(out, "paused law · 25m") {
		t.Errorf("paused row missing:\n%s", out)
	}
	empty, _ := Render(Screen{Profile: api.UserProfile{DisplayName: "Lea", TodayKey: "2026-12-16"}, Now: now, Width: 100, Height: 60})
	for _, s := range []string{"Lea", "Lv 1 Novice", "No study days yet.", "No sessions yet."} {
		if !strings.Contains(empty, s) {
			t.Errorf("empty profile lacks %q:\n%s", s, empty)
		}
	}
}

func TestHeatmapFillsItsBox(t *testing.T) {
	p := sample()
	today := Today(p, now)
	year := HeatmapModule(p, today, heatW(53))
	if got, want := lipgloss.Width(year.Body[1]), heatW(53); got != want {
		t.Errorf("heatmap row is %d wide, want %d (a year)", got, want)
	}
	if !strings.Contains(year.Note, "past year · first session 3 Mar") {
		t.Errorf("a year shows the first day: %q", year.Note)
	}
	short := HeatmapModule(p, today, heatW(10))
	if !strings.Contains(short.Note, "last 10 weeks") {
		t.Errorf("clipped heatmap should say so: %q", short.Note)
	}
}

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// TestGrid checks the page's geometry: every box starts at the
// page's left edge or the right column's, and ends at the page's right edge
// or the left column's; two boxes of a row have the same top and bottom.
func TestGrid(t *testing.T) {
	for _, w := range []int{60, 72, 94, 100, 112, 140, 164} {
		g := GridFor(w)
		if g.W > w || (g.Two && g.W != 2*g.Col+Gutter) {
			t.Fatalf("width %d: grid %+v", w, g)
		}
		for i, l := range Body(WithLive(sample(), now), Today(sample(), now), g) {
			rs := []rune(ansiRe.ReplaceAllString(l, ""))
			if len(rs) == 0 {
				continue
			}
			if len(rs) != g.W {
				t.Fatalf("width %d, line %d is %d wide, want %d: %q", w, i, len(rs), g.W, string(rs))
			}
			pairs := map[rune]rune{'╭': '╮', '│': '│', '╰': '╯'}
			if want := pairs[rs[0]]; want == 0 || rs[g.W-1] != want {
				t.Errorf("width %d, line %d: edges %q and %q: %q", w, i, rs[0], rs[g.W-1], string(rs))
			}
			if g.Two && (rs[g.Col-1] == '╮' || rs[g.Col-1] == '╯' || rs[g.Col+Gutter] == '╭' || rs[g.Col+Gutter] == '╰') {
				// A row of two: both open and close on the same lines.
				if pairs[rs[g.Col+Gutter]] != rs[g.Col-1] || rs[0] != rs[g.Col+Gutter] {
					t.Errorf("width %d, line %d: columns out of step: %q", w, i, string(rs))
				}
			}
		}
	}
}

// TestHeadlines: the hours all time and this week are drawn in large digits
// whenever the page has room, the other numbers under them, and both boxes
// are the same height.
func TestHeadlines(t *testing.T) {
	for _, h := range []float64{0, 0.4, 7.25, 99.9, 573, 1350, 12345} {
		if bigWidth(FormatHours(h), 1) == 0 {
			t.Errorf("no large digits for %q", FormatHours(h))
		}
	}
	p := WithLive(sample(), now)
	a, b := ProfileHeadlines(p, Today(p, now))
	for _, w := range []int{60, 72, 94, 112} {
		lines := GridFor(w).Headlines(a, b)
		out := ansiRe.ReplaceAllString(strings.Join(lines, "\n"), "")
		small, _ := bigText(a.Value, 1)
		wide, _ := bigText(a.Value, 2)
		if !strings.Contains(out, small[0]) && !strings.Contains(out, wide[0]) {
			t.Errorf("width %d: %s is not in large digits:\n%s", w, a.Value, out)
		}
		for _, s := range []string{"Total hours", "Hours this week", "longest", "best day", "today", "streak"} {
			if !strings.Contains(out, s) {
				t.Errorf("width %d: headlines lack %q:\n%s", w, s, out)
			}
		}
		if strings.Count(lines[0], "╭") != 2 || len(lines) > 8 {
			t.Errorf("width %d: want the two boxes side by side:\n%s", w, out)
		}
	}
	// Too narrow for two boxes: one under the other, the numbers plain.
	if lines := GridFor(44).Headlines(a, b); len(lines) < 8 {
		t.Errorf("width 44: %d lines, want the boxes stacked", len(lines))
	}
}
