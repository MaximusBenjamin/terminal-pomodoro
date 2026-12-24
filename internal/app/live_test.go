package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// B35: A pauses on subject 1, B runs on subject 2 and stops, A resumes: the
// Board and the phone get A's subject and planned time.
func TestB35ResumeAfterAnotherWindow(t *testing.T) {
	s := signedInLive(t)
	a := open(t, nil)
	a.key(" ")
	a.wait(300 * time.Millisecond)
	a.key(" ")
	a.wait(300 * time.Millisecond)
	b, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	// What B's start and stop write.
	if err := b.StartLiveState(2, 90, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.ClearLiveState(); err != nil {
		t.Fatal(err)
	}
	a.key(" ")
	a.wait(300 * time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	if got := fmt.Sprint(s.row["state"], " ", s.row["habit_id"], " ", s.row["planned_minutes"]); got != "running 1 25" {
		t.Errorf("A resumed, the row says %q, want running on subject 1 for 25 minutes", got)
	}
}

// B35: a recovery takes down only a live status that the closed run can have
// written: a timer started later is on another computer.
func TestB35RecoveryLeavesALaterTimer(t *testing.T) {
	yesterday := time.Now().Add(-24 * time.Hour)
	for name, c := range map[string]struct {
		started interface{}
		want    string
	}{
		"started a minute ago":        {time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), "running"},
		"started before the note":     {yesterday.Add(-time.Hour).UTC().Format(time.RFC3339), "idle"},
		"paused, no start in the row": {nil, "idle"},
	} {
		s := signedInLive(t)
		dir, err := api.DataDir()
		if err != nil {
			t.Fatal(err)
		}
		dir = filepath.Join(dir, "runs", "user-a")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		note := fmt.Sprintf(`{"version":1,"elapsed":30,"state":"running","parts":[{"habit_id":1,"start":%q}],"updated_at":%q}`,
			yesterday.Format(time.RFC3339), yesterday.Format(time.RFC3339))
		if err := os.WriteFile(filepath.Join(dir, "1-0000.json"), []byte(note), 0600); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.row = map[string]interface{}{"state": "running", "source": "terminal", "started_at": c.started}
		s.mu.Unlock()
		open(t, nil).wait(time.Second)
		if got := s.state(); got != c.want {
			t.Errorf("%s: live status %q, want %q", name, got, c.want)
		}
	}
}

// B43: paused here, a timer starts on the phone; then here the subject changes,
// the run is stopped, or tpom quits: the phone's row does not change.
func TestB43PausedHereRunningOnThePhone(t *testing.T) {
	for _, key := range []string{"j", "s", "quit"} {
		s := signedInLive(t)
		a := open(t, nil)
		a.send(common.HabitsLoadedMsg{Habits: []common.Habit{{ID: 1, Name: "Maths"}, {ID: 2, Name: "Art"}}})
		a.key(" ")
		a.wait(1300 * time.Millisecond)
		a.key(" ")
		a.wait(300 * time.Millisecond)
		now := time.Now().UTC().Format(time.RFC3339)
		s.mu.Lock()
		s.row = map[string]interface{}{"state": "running", "active": true, "source": "ios", "habit_id": 7, "planned_minutes": 50, "started_at": now, "updated_at": now, "elapsed_base_seconds": 0}
		s.mu.Unlock()
		if key != "quit" {
			a.key(key)
		} else if leave := a.m.(Model).LeaveLive(); leave != nil {
			_ = leave()
		}
		a.wait(500 * time.Millisecond)
		s.mu.Lock()
		got := fmt.Sprint(s.row["source"], " ", s.row["state"], " ", s.row["habit_id"])
		s.mu.Unlock()
		if got != "ios running 7" {
			t.Errorf("%s here: the phone's row says %q", key, got)
		}
	}
}
