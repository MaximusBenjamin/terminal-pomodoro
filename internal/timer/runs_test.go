package timer

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// A killed window is a child process: it plays a run on the real notes and
// ends without saving or freeing anything.

const killedEnv = "TPOM_TEST_KILLED"

// open is a window in offline use on the test's home folder, with the runs it
// finds there.
func open(t *testing.T) (Model, *api.Client) {
	t.Helper()
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	habits, err := c.ListHabits()
	if err != nil {
		t.Fatal(err)
	}
	m := New(c)
	m.SetHabits(habits)
	m.Recover()
	found := m // a copy: what it takes later is not in it
	t.Cleanup(found.Close)
	return m, c
}

// home sets up an empty home folder with one subject.
func home(t *testing.T) {
	t.Helper()
	testhome.New(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddHabit("Maths", "#ff0000"); err != nil {
		t.Fatal(err)
	}
}

// killed runs keys in another window and kills it. A key is pressed, "70s" is
// time passing, "idle" is an hour without keyboard or mouse, "later" is an hour
// passing on the clock, and "window" opens one more window beside the others,
// which die with it.
func killed(t *testing.T, keys ...string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestKilledWindow$")
	cmd.Env = append(os.Environ(), killedEnv+"="+strings.Join(keys, ","))
	if out, err := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() != 3 {
		t.Fatalf("the other window: %v\n%s", err, out)
	}
}

// TestKilledWindow is not a test: it is the window that is killed.
func TestKilledWindow(t *testing.T) {
	keys := os.Getenv(killedEnv)
	if keys == "" {
		return
	}
	m, _ := open(t)
	var others []Model                   // kept, so that their locks are too
	if strings.Contains(keys, "later") { // the clock is an hour behind until then
		timeNow = func() time.Time { return time.Now().Add(-time.Hour) }
	}
	for _, k := range strings.Split(keys, ",") {
		if d, err := time.ParseDuration(k); err == nil {
			m = run(m, d)
		} else if k == "idle" {
			m = away(m)
		} else if k == "later" {
			timeNow = time.Now
		} else if k == "window" {
			others = append(others, m)
			m, _ = open(t)
		} else {
			idle := m.state == Idle
			if m = press(m, k); idle && m.IsActive() {
				// Ticks take no real time: the run began long enough ago.
				m.startedAt = m.startedAt.Add(-5 * time.Hour)
			}
		}
	}
	os.Exit(3)
}

// offered checks that the window shows a recovered run of want seconds.
func offered(t *testing.T, m Model, want int) {
	t.Helper()
	if !m.IsConfirming() || m.elapsed != want || !strings.HasPrefix(m.lastErr, "tpom was closed during this session (until ") {
		t.Fatalf("confirming=%v elapsed=%d %q, want %d s offered", m.IsConfirming(), m.elapsed, m.lastErr, want)
	}
}

func sessionsOf(t *testing.T, c *api.Client) []api.SessionWithHabit {
	t.Helper()
	all, err := c.AllSessionsWithHabits()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// B29: whatever the window was doing when it was killed, the run is offered,
// saved once with y, and never offered again.
func TestB29KilledRunIsOfferedOnce(t *testing.T) {
	for name, c := range map[string]struct {
		keys []string
		want int
	}{
		"running":                        {[]string{" ", "70s"}, 70},
		"running, up to 10 s are lost":   {[]string{" ", "79s"}, 70},
		"paused":                         {[]string{" ", "73s", " "}, 73},
		"at the save question":           {[]string{" ", "73s", "s"}, 73},
		"in overtime":                    {[]string{"-", "-", "-", "-", " ", "330s"}, 330},
		"paused without an answer":       {[]string{" ", "900s", "idle", "700s"}, 1500},
		"after dropping unanswered time": {[]string{" ", "900s", "idle", "y", "900s", "idle", "700s", "n"}, 900},
	} {
		t.Run(name, func(t *testing.T) {
			home(t)
			killed(t, c.keys...)
			m, client := open(t)
			offered(t, m, c.want)
			if len(sessionsOf(t, client)) != 0 {
				t.Fatal("saved without asking")
			}
			m = press(m, " ")
			if m.state != Confirming {
				t.Fatalf("space answered the question: state %v", m.state)
			}
			if m = press(m, "y"); m.state != Idle {
				t.Fatalf("state %v after y: %q", m.state, m.lastErr)
			}
			all := sessionsOf(t, client)
			if len(all) != 1 || all[0].ActualSecs != c.want || all[0].HabitName != "Maths" {
				t.Fatalf("saved %+v, want %d s of Maths", all, c.want)
			}
			if again, _ := open(t); again.IsConfirming() || len(sessionsOf(t, client)) != 1 {
				t.Errorf("offered again after y")
			}
		})
	}
}

// B48: killed after the start that followed a long pause, the run is offered and
// saved with both parts.
func TestB48KilledAfterALongPause(t *testing.T) {
	home(t)
	killed(t, " ", "70s", " ", "later", " ", "40s")
	m, c := open(t)
	offered(t, m, 110)
	if !strings.Contains(m.View(), "Maths 1:10 · Maths 0:40") {
		t.Errorf("no split:\n%s", m.View())
	}
	m = press(m, "y")
	all := sessionsOf(t, c)
	if m.state != Idle || len(all) != 2 || all[0].ActualSecs+all[1].ActualSecs != 110 {
		t.Fatalf("state %v, %q, saved %+v", m.state, m.lastErr, all)
	}
}

// B29: x drops it for good; under a minute nothing is offered; at the
// recovered question itself it is offered again.
func TestB29DiscardShortAndKilledAgain(t *testing.T) {
	home(t)
	killed(t, " ", "70s")
	killed(t, "esc") // at the recovered question
	m, c := open(t)
	offered(t, m, 70)
	m = press(m, "x")
	if again, _ := open(t); m.state != Idle || again.IsConfirming() || len(sessionsOf(t, c)) != 0 {
		t.Fatalf("after x: state %v, offered again %v", m.state, again.IsConfirming())
	}
	killed(t, " ", "59s", " ")
	if m, _ = open(t); m.IsConfirming() || len(c.FreeRuns()) != 0 {
		t.Errorf("a run of 59 s was offered or kept")
	}
}

// B29: two killed windows are offered one after the other, oldest first.
func TestB29TwoKilledWindows(t *testing.T) {
	home(t)
	killed(t, " ", "70s", " ", "window", " ", "80s")
	// Both began just now: the first is moved an hour back, as they would
	// otherwise be of the same time.
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	notes, _ := filepath.Glob(filepath.Join(dir, "runs", "offline", "*.json"))
	if len(notes) != 2 {
		t.Fatalf("notes: %v", notes)
	}
	var note api.RunNote
	data, err := os.ReadFile(notes[0]) // by name, and a name begins with the start
	if err != nil || json.Unmarshal(data, &note) != nil {
		t.Fatalf("%s: %v", data, err)
	}
	note.Parts[0].Start = note.Parts[0].Start.Add(-time.Hour)
	if data, err = json.Marshal(note); err == nil {
		err = os.WriteFile(notes[0], data, 0600)
	}
	if err != nil {
		t.Fatal(err)
	}
	m, c := open(t)
	offered(t, m, 70)
	// A window opened meanwhile leaves both to this one.
	if other, _ := open(t); other.IsConfirming() {
		t.Fatal("a second window was offered a run the first one holds")
	}
	m = press(m, "y")
	offered(t, m, 80)
	m = press(m, "y")
	if all := sessionsOf(t, c); m.state != Idle || len(all) != 2 {
		t.Fatalf("state %v, saved %+v", m.state, all)
	}
}

// B13: a plan read from a note is brought within 5 to 120 minutes.
func TestB13PlanFromANoteIsBroughtWithinRange(t *testing.T) {
	for from, want := range map[int]int{1: 5, 5: 5, 50: 50, 120: 120, 121: 120, 100000: 120} {
		home(t)
		killed(t, " ", "70s")
		dir, err := api.DataDir()
		if err != nil {
			t.Fatal(err)
		}
		notes, _ := filepath.Glob(filepath.Join(dir, "runs", "offline", "*.json"))
		if len(notes) != 1 {
			t.Fatalf("notes: %v", notes)
		}
		data, err := os.ReadFile(notes[0])
		if err != nil {
			t.Fatal(err)
		}
		changed := strings.Replace(string(data), `"planned_minutes":25`, fmt.Sprintf(`"planned_minutes":%d`, from), 1)
		if err := os.WriteFile(notes[0], []byte(changed), 0600); err != nil {
			t.Fatal(err)
		}
		if m, _ := open(t); !m.IsConfirming() || m.plannedMinutes != want {
			t.Errorf("plan %d in the note: confirming=%v planned=%d, want %d", from, m.IsConfirming(), m.plannedMinutes, want)
		}
	}
}

// B29: a subject that is not listed any more keeps its session, and the timer
// moves to a listed one after the question.
func TestB29ArchivedSubject(t *testing.T) {
	home(t)
	killed(t, " ", "70s")
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddHabit("Art", "#000000"); err != nil {
		t.Fatal(err)
	}
	if err := c.ArchiveHabit(1); err != nil {
		t.Fatal(err)
	}
	m, _ := open(t)
	offered(t, m, 70)
	if strings.Contains(m.View(), "no subjects yet") {
		t.Errorf("says there are no subjects:\n%s", m.View())
	}
	m = press(m, "y")
	if all := sessionsOf(t, c); len(all) != 1 || all[0].HabitName != "Maths" || m.habit.Name != "Art" {
		t.Errorf("saved %+v, timer on %q", all, m.habit.Name)
	}
}

// B32: while another window's timer runs this one neither starts nor resumes,
// says so, and leaves the live status alone.
func TestB32TimerElsewhere(t *testing.T) {
	f := &fakeClient{taken: true}
	m := Model{client: f, plannedMinutes: 25, habit: common.Habit{ID: 1}}
	if m = press(m, " "); m.state != Idle || m.lastErr != elsewhere || f.writes.Load() != 0 {
		t.Fatalf("start: state %v, %q", m.state, m.lastErr)
	}
	f.taken = false
	m = press(run(press(m, " "), time.Minute), " ")
	if m.state != Paused || m.lastErr != "" {
		t.Fatalf("state %v, %q", m.state, m.lastErr)
	}
	f.taken = true
	if m = press(m, " "); m.state != Paused || m.lastErr != elsewhere {
		t.Fatalf("resume: state %v, %q", m.state, m.lastErr)
	}
	got, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if got.state != Confirming || cmd != nil || got.lastErr != "" {
		t.Errorf("s from paused: state %v, a live write %v, %q", got.state, cmd != nil, got.lastErr)
	}
	if m.MayClearLive() {
		t.Error("quitting would clear the other window's live status")
	}
	f.taken = false
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")}); cmd == nil || !m.MayClearLive() {
		t.Error("stopping with no other timer does not clear the live status")
	}
}

// B44: killed at the question the limit opened, the run is offered once, at 2 h.
func TestB44KilledAtTheQuestion(t *testing.T) {
	home(t)
	killed(t, " ", "7300s")
	m, c := open(t)
	offered(t, m, 7200)
	m = press(m, "y")
	if all := sessionsOf(t, c); m.state != Idle || len(all) != 1 || all[0].ActualSecs != 7200 {
		t.Fatalf("state %v, saved %+v", m.state, all)
	}
	if again, _ := open(t); again.IsConfirming() {
		t.Error("offered again")
	}
}

// B44: a run of 3 hours noted by an older build is offered with its real length.
func TestB44LongerNoteFromAnOlderBuild(t *testing.T) {
	home(t)
	killed(t, " ", "70s")
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	notes, _ := filepath.Glob(filepath.Join(dir, "runs", "offline", "*.json"))
	if len(notes) != 1 {
		t.Fatalf("notes: %v", notes)
	}
	data, err := os.ReadFile(notes[0])
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), `"elapsed":70`, `"elapsed":10800`, 1)
	if err := os.WriteFile(notes[0], []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	m, c := open(t)
	offered(t, m, 10800)
	if view := m.View(); !showsBig(view, "3:00:00") || strings.Contains(view, "at most 2 hours") {
		t.Errorf("the question:\n%s", view)
	}
	m = press(m, "y")
	// Saved in pieces of at most 2 hours, newest first.
	if all := sessionsOf(t, c); m.state != Idle || len(all) != 2 || all[0].ActualSecs != 3600 || all[1].ActualSecs != 7200 {
		t.Errorf("state %v, saved %+v", m.state, all)
	}
}

// fullDisk is a client that cannot save.
type fullDisk struct{ *api.Client }

func (fullDisk) KeepSessions([]api.NewSession) error { return errors.New("the disk is full") }

// B60: a run that could not be saved as the hours move is free again at once:
// the next try, in this window or another, saves it once.
func TestB60RunThatCannotBeSavedIsFree(t *testing.T) {
	home(t)
	killed(t, " ", "70s")
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	first := New(c)
	first.client = fullDisk{c}
	first.KeepRecovered()
	if n := len(sessionsOf(t, c)); n != 0 {
		t.Fatalf("%d saved on a full disk", n)
	}
	for range 2 {
		again := New(c)
		again.KeepRecovered()
		if all := sessionsOf(t, c); len(all) != 1 || all[0].ActualSecs != 70 {
			t.Fatalf("after another try: %+v", all)
		}
	}
}

// B60: closing a window with a run at the save question and one more waiting
// removes neither: the next window is offered both, once each.
func TestB60ClosingRemovesNothing(t *testing.T) {
	home(t)
	killed(t, " ", "70s", " ", "window", " ", "80s")
	m, _ := open(t)
	if !m.IsConfirming() || len(m.waiting) != 1 {
		t.Fatalf("confirming=%v, %d waiting", m.IsConfirming(), len(m.waiting))
	}
	m.Close()
	m, c := open(t)
	var got []int
	for m.IsConfirming() {
		got = append(got, m.elapsed)
		m = press(m, "x") // not saved: both began in the same second
	}
	slices.Sort(got)
	if !slices.Equal(got, []int{70, 80}) {
		t.Errorf("offered %v after closing, want 70 and 80", got)
	}
	if left := c.FreeRuns(); len(left) != 0 {
		t.Errorf("%d notes left", len(left))
	}
}
