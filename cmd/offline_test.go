package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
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
		at := start.Add(time.Duration(name[0]-'0') * time.Second).Format(time.RFC3339)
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
