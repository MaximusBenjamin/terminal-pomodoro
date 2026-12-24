package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// G3: offline runs that tpom was closed during move to the account with the
// offline hours: from a minute on, without a question; shorter ones are dropped.
// This uses only what the old code offered, so it runs on it too.
func TestG3LeftoverOfflineRunsMoveAlong(t *testing.T) {
	var posted []map[string]interface{}
	client, _ := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/rest/v1/sessions" {
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &posted); err != nil {
				t.Error(err)
			}
			return
		}
		if r.Method == "POST" {
			w.Write([]byte(`[{"id":1}]`))
			return
		}
		if r.URL.Path == "/rest/v1/user_settings" {
			w.Write([]byte(`{"setup_done":true}`))
			return
		}
		w.Write([]byte(`[]`))
	})
	offline, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	habit, err := offline.AddHabit("Maths", "#ff0000")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(dir, "runs", "offline")
	if err := os.MkdirAll(runs, 0700); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	for name, run := range map[string]struct {
		elapsed int
		state   string
	}{"1-0000": {70, "running"}, "2-0000": {59, "paused"}, "3-0000": {600, "asking"}} {
		at := start.Add(time.Duration(name[0]-'0') * 15 * time.Minute).Format(time.RFC3339)
		note := fmt.Sprintf(`{"version":1,"planned_minutes":25,"elapsed":%d,"state":%q,"parts":[{"habit_id":%d,"from":0,"start":%q}],"updated_at":%q}`,
			run.elapsed, run.state, habit, at, at)
		if err := os.WriteFile(filepath.Join(runs, name+".json"), []byte(note), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := moveOfflineData(client); err != nil {
		t.Fatal(err)
	}
	var seconds []float64
	for _, row := range posted {
		seconds = append(seconds, row["actual_seconds"].(float64))
	}
	if fmt.Sprint(seconds) != "[70 600]" {
		t.Errorf("sessions of %v seconds arrived, want 70 and 600", seconds)
	}
	if left, _ := filepath.Glob(filepath.Join(runs, "*.json")); len(left) != 0 {
		t.Errorf("notes left: %v", left)
	}
}

// killedMoveEnv marks the tpom that TestG3KilledWhileRunsMoveAlong starts and
// kills.
const killedMoveEnv = "TPOM_TEST_MOVE"

func TestG3MoveChild(t *testing.T) {
	if os.Getenv(killedMoveEnv) == "" {
		return
	}
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = moveOfflineData(c) // fails while the server does
}

// G3: tpom is killed at any moment while leftover offline runs move along, and
// started again, over and over. Every run arrives once.
func TestG3KilledWhileRunsMoveAlong(t *testing.T) {
	seed := time.Now().UnixNano()
	t.Log("seed", seed)
	r := rand.New(rand.NewSource(seed))
	for round := 0; round < 12; round++ {
		var mu sync.Mutex
		down := true
		arrived := map[float64]int{} // by length, different for every run
		client, _ := quitting(t, func(w http.ResponseWriter, q *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case down:
				w.WriteHeader(500)
			case q.Method == "POST" && q.URL.Path == "/rest/v1/sessions":
				var rows []map[string]interface{}
				if err := json.NewDecoder(q.Body).Decode(&rows); err != nil {
					t.Error(err)
				}
				for _, row := range rows {
					arrived[row["actual_seconds"].(float64)]++
				}
			case q.Method == "POST":
				w.Write([]byte(`[{"id":1}]`))
			case q.URL.Path == "/rest/v1/user_settings":
				w.Write([]byte(`{"setup_done":true}`))
			default:
				w.Write([]byte(`[]`))
			}
		})
		offline, err := api.NewOfflineClient()
		if err != nil {
			t.Fatal(err)
		}
		habit, err := offline.AddHabit("Maths", "#ff0000")
		if err != nil {
			t.Fatal(err)
		}
		dir, err := api.DataDir()
		if err != nil {
			t.Fatal(err)
		}
		runs := filepath.Join(dir, "runs", "offline")
		if err := os.MkdirAll(runs, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "offline.json")

		want := map[float64]int{}
		for i := 0; i < 2+r.Intn(7); i++ {
			start := time.Now().Add(time.Duration(i-100) * time.Minute).Truncate(time.Second)
			note := api.RunNote{Version: 1, PlannedMinutes: 25, Elapsed: 100 + i, UpdatedAt: time.Now(),
				State: []string{"running", "paused", "asking", "saving"}[r.Intn(4)],
				Parts: []api.RunPart{{HabitID: habit, Start: start}}}
			if note.State == "saving" { // cut off before or after it was kept
				note.Sessions = []api.NewSession{{HabitID: habit, PlannedMinutes: 25, ActualSeconds: note.Elapsed, Start: start}}
				if r.Intn(2) == 0 {
					if err := offline.KeepSessions(append([]api.NewSession(nil), note.Sessions...)); err != nil {
						t.Fatal(err)
					}
				}
			}
			want[float64(note.Elapsed)] = 1
			data, err := json.Marshal(note)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(runs, fmt.Sprintf("%d-%04x.json", start.UnixNano(), i)), data, 0600); err != nil {
				t.Fatal(err)
			}
		}

		// Killed as soon as the offline file changes, which is between keeping a
		// run and removing its note, or else at a random moment.
		for start := 0; start < 12; start++ {
			before, _ := os.Stat(file)
			child := exec.Command(os.Args[0], "-test.run=^TestG3MoveChild$")
			child.Env = append(os.Environ(), killedMoveEnv+"=1")
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				_ = child.Wait()
				close(done)
			}()
			var moment <-chan time.Time
			if r.Intn(4) == 0 {
				moment = time.After(time.Duration(r.Intn(60)) * time.Millisecond)
			}
		watch:
			for {
				select {
				case <-done:
					break watch
				case <-moment:
					break watch
				default:
				}
				if now, err := os.Stat(file); moment == nil && err == nil && (before == nil || !os.SameFile(before, now)) {
					break
				}
			}
			_ = child.Process.Kill()
			<-done
		}

		mu.Lock()
		down = false
		mu.Unlock()
		if _, err := moveOfflineData(client); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		if fmt.Sprint(arrived) != fmt.Sprint(want) {
			t.Errorf("round %d: arrived (seconds:times) %v, want %v", round, arrived, want)
		}
		mu.Unlock()
		if left, _ := filepath.Glob(filepath.Join(runs, "*.json")); len(left) != 0 {
			t.Errorf("round %d: notes left: %v", round, left)
		}
	}
}
