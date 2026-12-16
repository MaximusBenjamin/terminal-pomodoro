package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// offlineHome points HOME at a temporary folder, so the offline file is a
// fresh one, never the real ~/.pomo.
func offlineHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv(EnvSupabaseURL, "")
	t.Setenv(EnvSupabaseAnonKey, "")
}

func TestOfflineClientKeepsEverythingInTheFile(t *testing.T) {
	offlineHome(t)
	if HasOfflineData() {
		t.Fatal("fresh home has offline data")
	}
	c, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if !c.Offline() || !HasOfflineData() {
		t.Fatal("offline client should create the file")
	}
	maths, _ := c.AddHabit("maths", "#fff")
	bio, _ := c.AddHabit("biology", "#000")
	now := time.Now()
	if err := c.CreateSession(maths, 50, 3000, 0, true, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateManualSession(bio, now.Add(-3*time.Hour), now.Add(-2*time.Hour), 1800); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateSession(maths, 50, 60, 0, true, now.Add(time.Hour)); err == nil {
		t.Error("a session ending in the future was kept")
	}

	// A new client (the next start) reads the same file.
	c, _ = NewOfflineClient()
	hs, _ := c.ListHabits()
	if len(hs) != 2 || hs[0].Name != "biology" {
		t.Errorf("habits %v", hs)
	}
	all, _ := c.AllTimeHours()
	if all < 1.33 || all > 1.34 {
		t.Errorf("all-time hours %v, want 1.33", all)
	}
	ss, _ := c.ListSessionsWithHabits(10)
	if len(ss) != 2 || ss[0].HabitName != "maths" {
		t.Errorf("sessions %+v", ss)
	}
	if err := c.UpdateSession(ss[0].ID, bio, ss[0].StartTime, 600, 0); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSession(ss[1].ID); err != nil {
		t.Fatal(err)
	}
	ss, _ = c.ListSessionsWithHabits(10)
	if len(ss) != 1 || ss[0].HabitName != "biology" || ss[0].ActualSecs != 600 {
		t.Errorf("after edit and delete %+v", ss)
	}

	td, err := c.AddTodo("read")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.ToggleTodo(td.ID, true)
	todos, _ := c.ListTodos(EffectiveDate(time.Now().Local()))
	if len(todos) != 1 || !todos[0].Completed || todos[0].CompletedAt == nil {
		t.Errorf("todos %+v", todos)
	}

	_ = c.SaveProfile(map[string]interface{}{"daily_goal_minutes": 150, "setup_done": true})
	_ = c.SetLeeway(2)
	p, _ := c.GetProfile()
	if p.DailyGoalMinutes != 150 || !p.SetupDone || p.LeewayPerWeek != 2 {
		t.Errorf("profile %+v", p)
	}

	if _, err := c.MyGroups(); !errors.Is(err, ErrOffline) {
		t.Errorf("groups offline: %v", err)
	}
	if ls, err := c.GetLiveState(); ls != nil || err != nil {
		t.Errorf("live state offline: %v %v", ls, err)
	}
	if err := c.StartLiveState(maths, 50, now); err != nil {
		t.Errorf("live timer offline should be a no-op: %v", err)
	}
}

func TestUploadOfflineMovesItToTheAccount(t *testing.T) {
	offlineHome(t)
	off, _ := NewOfflineClient()
	maths, _ := off.AddHabit("Maths", "#fff")
	_, _ = off.AddHabit("art", "#000")
	_ = off.CreateSession(maths, 50, 3600, 0, true, time.Now().Add(-2*time.Hour))
	_, _ = off.AddTodo("read")

	var mu sync.Mutex
	var posted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/rest/v1/habits"):
			w.Write([]byte(`[{"id":7,"name":"maths","color":"#abc"}]`))
		case r.Method == "POST" && r.URL.Path == "/rest/v1/habits":
			posted = append(posted, "habit "+string(body))
			w.Write([]byte(`[{"id":8,"name":"art"}]`))
		case r.Method == "POST":
			posted = append(posted, r.URL.Path+" "+string(body))
			w.WriteHeader(201)
		case r.URL.Path == "/rest/v1/user_settings":
			w.Write([]byte(`{"setup_done":true}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &Client{baseURL: srv.URL, userID: "u1", httpClient: srv.Client()}

	sum, err := c.UploadOffline()
	if err != nil {
		t.Fatal(err)
	}
	if sum.Sessions != 1 || sum.Habits != 1 || sum.Todos != 1 || sum.Hours != 1 {
		t.Errorf("summary %+v", sum)
	}
	var sessions string
	for _, p := range posted {
		if strings.HasPrefix(p, "/rest/v1/sessions ") {
			sessions = strings.TrimPrefix(p, "/rest/v1/sessions ")
		}
	}
	var rows []map[string]interface{}
	if err := json.Unmarshal([]byte(sessions), &rows); err != nil || len(rows) != 1 || rows[0]["habit_id"] != float64(7) {
		t.Errorf("sessions posted %q (%v): want one, on the account's own maths (7)", sessions, err)
	}
	if HasOfflineData() {
		t.Error("the offline file is still there: it would be uploaded again")
	}
	dir, _ := DataDir()
	if backups, _ := filepath.Glob(filepath.Join(dir, "offline-uploaded-*.json")); len(backups) != 1 {
		t.Errorf("backups %v", backups)
	}
	if _, err := os.Stat(filepath.Join(dir, offlineFile)); !os.IsNotExist(err) {
		t.Errorf("offline file: %v", err)
	}
}

func TestUploadOfflineKeepsTheFileWhenSessionsFail(t *testing.T) {
	offlineHome(t)
	off, _ := NewOfflineClient()
	h, _ := off.AddHabit("maths", "#fff")
	_ = off.CreateSession(h, 50, 3600, 0, true, time.Now().Add(-2*time.Hour))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET":
			w.Write([]byte(`[{"id":7,"name":"maths"}]`))
		default:
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	c := &Client{baseURL: srv.URL, userID: "u1", httpClient: srv.Client()}
	if _, err := c.UploadOffline(); err == nil {
		t.Fatal("want an error")
	}
	if !HasOfflineData() {
		t.Error("the offline file is gone after a failed upload")
	}
}
