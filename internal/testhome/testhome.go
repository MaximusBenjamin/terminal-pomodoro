// Package testhome gives tests a home folder of their own. Only tests use it.
package testhome

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// New makes an empty home folder and points tpom at it. When the test ends no
// lock may be held there: Windows does not remove a folder with an open file
// in it, and this says so on every system.
func New(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Cleanup(func() { check(t, dir) }) // after the test's own, before the removal
	return dir
}

// check fails the test when a lock file under dir is still held after 2
// seconds, which is how long the removal keeps trying on Windows.
func check(t testing.TB, dir string) {
	t.Helper()
	for until := time.Now().Add(2 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var left []string
		_ = filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".lock") && held(path) {
				left = append(left, strings.TrimPrefix(path, dir))
			}
			return nil
		})
		if len(left) == 0 {
			return
		}
		if time.Now().After(until) {
			t.Errorf("locks still held at the end of the test: %v", left)
			return
		}
	}
}
