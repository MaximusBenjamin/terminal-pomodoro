package api

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Another Supabase project, such as a local `supabase start` stack for
// development, is chosen with both of these. Its sign-in, offline sessions
// and settings are kept in their own folder (see DataDir), so working against
// it never reads or overwrites the sign-in for the real project.
const (
	EnvSupabaseURL     = "TPOM_SUPABASE_URL"
	EnvSupabaseAnonKey = "TPOM_SUPABASE_ANON_KEY"
)

// backend returns the Supabase URL and anon key to use.
func backend() (baseURL, anonKey string, err error) {
	u, k := os.Getenv(EnvSupabaseURL), os.Getenv(EnvSupabaseAnonKey)
	if u == "" && k == "" {
		return supabaseURL, supabaseAnonKey, nil
	}
	if u == "" || k == "" {
		return "", "", fmt.Errorf("set both %s and %s, or neither", EnvSupabaseURL, EnvSupabaseAnonKey)
	}
	parsed, perr := url.Parse(u)
	if perr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", "", fmt.Errorf("%s is not an http(s) URL: %q", EnvSupabaseURL, u)
	}
	return strings.TrimRight(u, "/"), k, nil
}

var unsafePathChars = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// DataDir is the folder for the sign-in, offline sessions and cached
// settings: ~/.pomo, or ~/.pomo/backends/<host> for another Supabase project
// chosen with TPOM_SUPABASE_URL. It is created if needed.
func DataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("getting home dir: %w", err)
	}
	dir := filepath.Join(home, ".pomo")
	if base, _, err := backend(); err != nil {
		return "", err
	} else if base != supabaseURL {
		host := "custom"
		if p, err := url.Parse(base); err == nil && p.Host != "" {
			host = p.Host
		}
		dir = filepath.Join(dir, "backends", unsafePathChars.ReplaceAllString(host, "_"))
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return dir, nil
}
