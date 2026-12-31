package app

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// homeSum is a checksum of every file under the home folder.
func homeSum(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.New()
	err = filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		fmt.Fprintf(sum, "%s %x\n", path, sha256.Sum256(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sum.Sum(nil))
}

// subjectHours is the Subjects page: each subject's hours as text.
func subjectHours(m tea.Model) string {
	a := m.(Model)
	a.activeTab = common.StatsTab // also at the save question, which holds the Timer
	return words(onScreen(keys(sized(a, 100, 30), "2"), 30))
}

// begunBefore moves the run's start back: the test's ticks take no time, and a
// session cannot be saved that ends in the future.
func begunBefore(m tea.Model, d time.Duration) tea.Model {
	a := m.(Model)
	f := reflect.ValueOf(&a.timer).Elem().FieldByName("startedAt")
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Set(reflect.ValueOf(time.Now().Add(-d)))
	return a
}

// loadStats is m with its sessions read again.
func loadStats(m tea.Model) tea.Model {
	m, _ = m.Update(m.(Model).stats.Init()())
	return m
}

func withTwoHours(t *testing.T) (tea.Model, int) {
	t.Helper()
	testhome.New(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.AddHabit("maths", "#ff9e64")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.KeepSessions([]api.NewSession{{HabitID: id, ActualSeconds: 7200, Start: time.Now().AddDate(0, 0, -10)}}); err != nil {
		t.Fatal(err)
	}
	habits, err := c.ListHabits()
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = New(c)
	m, _ = m.Update(common.HabitsLoadedMsg{Habits: habits})
	return loadStats(m), id
}

func TestStatsCountsTheRunningTimer(t *testing.T) {
	idle, _ := withTwoHours(t)
	before := homeSum(t)
	if got := subjectHours(idle); !strings.Contains(got, "2h 00m") || strings.Contains(got, "2h 25m") {
		t.Fatalf("before:\n%s", got)
	}
	if homeSum(t) != before {
		t.Error("opening Stats changed a file")
	}

	running, wait := ticks(t, idle)
	running = wait(running, 25*60)
	want := func(what string, m tea.Model, hours string) {
		t.Helper()
		if got := subjectHours(m); !strings.Contains(got, hours) || strings.Contains(got, "2h 50m") {
			t.Errorf("%s, want %s:\n%s", what, hours, got)
		}
	}
	want("running", running, "2h 25m")
	want("running, read again", loadStats(running), "2h 25m")
	paused := keys(running, " ")
	want("paused", paused, "2h 25m")
	stopped := keys(paused, "s")
	want("at the save question", stopped, "2h 25m")
	want("discarded", keys(stopped, "x", "y"), "2h 00m")
}

func TestStatsCountsASavedRunOnce(t *testing.T) {
	idle, _ := withTwoHours(t)
	running, wait := ticks(t, idle)
	running = wait(running, 25*60)
	saved := keys(begunBefore(running, 30*time.Minute), "s", "y")
	if saved.(Model).timer.IsConfirming() {
		t.Fatalf("not saved:\n%s", words(onScreen(saved, 24)))
	}
	if got := subjectHours(saved); strings.Contains(got, "2h 50m") {
		t.Errorf("saved, not read again yet:\n%s", got)
	}
	if got := subjectHours(loadStats(saved)); !strings.Contains(got, "2h 25m") || strings.Contains(got, "2h 50m") {
		t.Errorf("saved:\n%s", got)
	}
}

func TestStatsCountsARunOnAnotherDevice(t *testing.T) {
	idle, id := withTwoHours(t)
	with := func(ls common.LiveState) tea.Model {
		a := idle.(Model)
		f := reflect.ValueOf(&a.timer).Elem().FieldByName("remote")
		reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Set(reflect.ValueOf(&ls))
		m, _ := a.Update(nil)
		return m
	}
	ls := common.LiveState{State: "running", Active: true, HabitID: id, Source: "ios",
		StartedAt: time.Now().Add(-25 * time.Minute), UpdatedAt: time.Now()}
	if got := subjectHours(with(ls)); !strings.Contains(got, "2h 25m") {
		t.Errorf("running elsewhere:\n%s", got)
	}
	ls.UpdatedAt = time.Now().Add(-time.Hour)
	if got := subjectHours(with(ls)); strings.Contains(got, "2h 25m") {
		t.Errorf("a stale run:\n%s", got)
	}
}
