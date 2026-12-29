package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The first screen says what stayed, with the home folder written ~.
func TestDeletedText(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if got := deletedText(nil, nil); got != "Your account is deleted." {
		t.Errorf("%q", got)
	}
	got := deletedText([]string{filepath.Join(home, ".pomo", "pomo.db")}, []string{filepath.Join(home, ".pomo", "cache_x.json")})
	want := "Your account is deleted.\nKept on this computer:\n  " + filepath.Join("~", ".pomo", "pomo.db") +
		"\nCould not be removed, delete it yourself:\n  " + filepath.Join("~", ".pomo", "cache_x.json")
	if got != want || strings.Contains(got, home) {
		t.Errorf("%q\nwant %q", got, want)
	}
}
