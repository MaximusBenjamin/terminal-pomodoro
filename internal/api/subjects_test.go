package api

import (
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// Two offline windows that add one name, in two spellings, at the same moment
// leave one subject.
func TestTwoOfflineWindowsAddOneSubject(t *testing.T) {
	testhome.New(t)
	var windows [2]*Client
	for i := range windows {
		c, err := NewOfflineClient()
		if err != nil {
			t.Fatal(err)
		}
		windows[i] = c
	}
	for round := range 200 {
		name := "Latin " + strconv.Itoa(round)
		var wg sync.WaitGroup
		var errs [2]error
		for i, spelled := range []string{name, strings.ToLower(name)} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = windows[i].AddHabit(spelled, "#ff0000")
			}()
		}
		wg.Wait()
		habits, err := windows[0].ListHabits()
		if err != nil || len(habits) != round+1 || (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("round %d: %d subjects, %v, errors %v", round, len(habits), err, errs)
		}
	}
}
