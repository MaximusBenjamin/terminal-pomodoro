package api

import (
	"path/filepath"
	"testing"
)

// setHome points os.UserHomeDir at dir: $HOME on Unix, %USERPROFILE% on
// Windows.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func TestBackendDefaultsToTheRealProject(t *testing.T) {
	t.Setenv(EnvSupabaseURL, "")
	t.Setenv(EnvSupabaseAnonKey, "")
	setHome(t, t.TempDir())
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
	home := t.TempDir()
	setHome(t, home)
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
	setHome(t, t.TempDir())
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
