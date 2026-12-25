package api

import (
	"path/filepath"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

func TestBackendDefaultsToTheRealProject(t *testing.T) {
	t.Setenv(EnvSupabaseURL, "")
	t.Setenv(EnvSupabaseAnonKey, "")
	testhome.New(t)
	u, k, err := backend()
	if err != nil || u != supabaseURL || k != supabaseAnonKey {
		t.Fatalf("backend() = %q, %q, %v", u, k, err)
	}
	dir, err := DataDir()
	if err != nil || filepath.Base(dir) != ".pomo" {
		t.Fatalf("DataDir() = %q, %v; want ~/.pomo", dir, err)
	}
}

func TestBackendOverrideKeepsItsOwnSignIn(t *testing.T) {
	home := testhome.New(t)
	t.Setenv(EnvSupabaseURL, "http://127.0.0.1:54321/")
	t.Setenv(EnvSupabaseAnonKey, "local-key")
	u, k, err := backend()
	if err != nil || u != "http://127.0.0.1:54321" || k != "local-key" {
		t.Fatalf("backend() = %q, %q, %v", u, k, err)
	}
	dir, err := DataDir()
	if want := filepath.Join(home, ".pomo", "backends", "127.0.0.1_54321"); err != nil || dir != want {
		t.Fatalf("DataDir() = %q, %v; want %q", dir, err, want)
	}
	path, _ := authFilePath()
	if filepath.Dir(path) != dir {
		t.Errorf("auth file %q is not in %q", path, dir)
	}
}

func TestBackendOverrideNeedsBoth(t *testing.T) {
	testhome.New(t)
	t.Setenv(EnvSupabaseAnonKey, "")
	for _, u := range []string{"http://127.0.0.1:54321"} {
		t.Setenv(EnvSupabaseURL, u)
		if _, _, err := backend(); err == nil {
			t.Errorf("URL without key: no error")
		}
		if _, err := DataDir(); err == nil {
			t.Errorf("DataDir with half an override: no error")
		}
	}
	t.Setenv(EnvSupabaseURL, "127.0.0.1:54321")
	t.Setenv(EnvSupabaseAnonKey, "k")
	if _, _, err := backend(); err == nil {
		t.Errorf("URL without scheme: no error")
	}
}
