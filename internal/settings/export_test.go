package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// Settings as the app shows it in an 80x24 window: 72 by 18.
func settingsAt80x24(t *testing.T) Model {
	t.Helper()
	home := filepath.Join(t.TempDir(), "a home folder with a name so long that its path takes two lines")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(api.EnvSupabaseURL, "")
	t.Setenv(api.EnvSupabaseAnonKey, "")
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	m, _ := New(c).Update(tea.WindowSizeMsg{Width: 72, Height: 18})
	habits := make([]common.Habit, 12)
	for i := range habits {
		habits[i] = common.Habit{ID: i + 1, Name: "Subject"}
	}
	m, _ = m.Update(common.HabitsLoadedMsg{Habits: habits})
	return m
}

// screen is the view without colours and line breaks.
func screen(t *testing.T, m Model) string {
	t.Helper()
	view := ansi.Strip(m.View())
	if w, h := lipgloss.Size(view); w > 72 || h > 18 {
		t.Errorf("%d by %d does not fit in 72 by 18:\n%s", w, h, view)
	}
	return strings.Join(strings.Fields(view), "")
}

func TestExportFromSettings(t *testing.T) {
	m := settingsAt80x24(t)
	if s := screen(t, m); !strings.Contains(s, "Exportmydata") || !strings.Contains(s, "[e]") {
		t.Errorf("no export line: %s", s)
	}
	home, _ := os.UserHomeDir()
	if err := os.WriteFile(filepath.Join(home, ".pomo", "pomo.db"), []byte("not a database"), 0600); err != nil {
		t.Fatal(err)
	}
	e := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")}
	m, cmd := m.Update(e)
	if s := screen(t, m); !strings.Contains(s, "Exportingyourdata…") {
		t.Errorf("does not say it is exporting: %s", s)
	}
	if _, again := m.Update(e); again != nil {
		t.Error("a second export starts while one runs")
	}
	m, _ = m.Update(cmd())
	made, _ := filepath.Glob(filepath.Join(home, "tpom-export-*"))
	if len(made) != 1 {
		t.Fatalf("exports made: %q", made)
	}
	if s := screen(t, m); !strings.Contains(s, strings.Join(strings.Fields(made[0]), "")) {
		t.Errorf("the full path %s is not shown: %s", made[0], s)
	} else if !strings.Contains(s, "Notcomplete.tpomcouldnotread:pomo.db(copiedasitis)") {
		t.Errorf("does not say what is missing: %s", s)
	}

	// The next one fails: the reason takes the place of the path.
	if err := os.WriteFile(filepath.Join(home, ".pomo", "offline.json"), []byte("{half"), 0600); err != nil {
		t.Fatal(err)
	}
	m, cmd = m.Update(e)
	m, _ = m.Update(cmd())
	if s := screen(t, m); !strings.Contains(s, "Notexported:reading") || strings.Contains(s, "Yourdataisin") {
		t.Errorf("the reason is not shown: %s", s)
	}
}
