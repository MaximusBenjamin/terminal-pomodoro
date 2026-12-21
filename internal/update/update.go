// Package update tells people when a newer tpom release exists and installs
// it with `tpom update`.
package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// EnvNoCheck turns the daily check for a newer release off when set to
// anything but "" or "0".
const EnvNoCheck = "TPOM_NO_UPDATE_CHECK"

const (
	repo          = "MaximusBenjamin/terminal-pomodoro"
	latestURL     = "https://api.github.com/repos/" + repo + "/releases/latest"
	checkInterval = 24 * time.Hour
	cacheFile     = "update-check.json"
)

// Disabled reports that the update check is switched off with EnvNoCheck.
func Disabled() bool {
	v := os.Getenv(EnvNoCheck)
	return v != "" && v != "0"
}

// IsDev reports a build that is not a release (version unset or "dev").
func IsDev(version string) bool {
	v := strings.TrimSpace(version)
	return v == "" || v == "dev"
}

// parse reads "v1.2.3", "1.2.3" or "1.2.3-rc1" as numbers; ok is false for
// anything else.
func parse(v string) (parts [3]int, ok bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	fields := strings.Split(v, ".")
	if len(fields) == 0 || len(fields) > 3 {
		return parts, false
	}
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

// Newer reports that latest is a higher version than current. A version
// that cannot be read is never newer.
func Newer(current, latest string) bool {
	c, ok1 := parse(current)
	l, ok2 := parse(latest)
	if !ok1 || !ok2 {
		return false
	}
	for i := range c {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// IsHomebrew reports that an executable path is inside a Homebrew prefix
// (a Cellar folder, or the opt/ links to it).
func IsHomebrew(path string) bool {
	p := filepath.ToSlash(path)
	return strings.Contains(p, "/Cellar/") || strings.Contains(p, "/Homebrew/") || strings.Contains(p, "/homebrew/opt/")
}

// executable returns the real path of the running binary.
func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe, nil
}

// UpdateCommand is the command that updates the running tpom.
func UpdateCommand() string {
	if exe, err := executable(); err == nil && IsHomebrew(exe) {
		return "brew upgrade tpom"
	}
	return "tpom update"
}

// Banner is the one line shown when a release newer than version exists
// ("" when there is none).
func Banner(version, latest string) string {
	if IsDev(version) || !Newer(version, latest) {
		return ""
	}
	return fmt.Sprintf("tpom v%s available - run: %s", strings.TrimPrefix(latest, "v"), UpdateCommand())
}

type cache struct {
	Checked time.Time `json:"checked"`
	Latest  string    `json:"latest"`
}

func cachePath() (string, error) {
	dir, err := api.DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, cacheFile), nil
}

// Check returns the newest release version, asking GitHub at most once a
// day (the answer and the time are kept in the data folder). It returns ""
// on any error. Call it in the background.
func Check(ctx context.Context) string {
	path, err := cachePath()
	if err != nil {
		return ""
	}
	return check(ctx, path, latestURL, http.DefaultClient, time.Now())
}

func check(ctx context.Context, path, url string, client *http.Client, now time.Time) string {
	var c cache
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &c) == nil {
		if age := now.Sub(c.Checked); age >= 0 && age < checkInterval {
			return c.Latest
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	tag, err := fetchLatest(ctx, client, url)
	if err != nil {
		return ""
	}
	if data, err := json.Marshal(cache{Checked: now, Latest: tag}); err == nil {
		_ = os.WriteFile(path, data, 0600)
	}
	return tag
}

func fetchLatest(ctx context.Context, client *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "tpom")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github: %s", resp.Status)
	}
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return "", err
	}
	if _, ok := parse(rel.Tag); !ok {
		return "", fmt.Errorf("unreadable tag %q", rel.Tag)
	}
	return rel.Tag, nil
}

// CleanupOld removes the tpom.exe.old a Windows update leaves behind.
func CleanupOld() {
	if runtime.GOOS != "windows" {
		return
	}
	if exe, err := executable(); err == nil {
		_ = os.Remove(exe + ".old")
	}
}

// --- tpom update ---

// ChecksumFor finds the SHA-256 listed for name in a checksums.txt
// ("<hex>  <file>" per line).
func ChecksumFor(checksums, name string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(checksums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum listed for %s", name)
}

// VerifyChecksum checks that data hashes to the SHA-256 listed for name.
func VerifyChecksum(data []byte, checksums, name string) error {
	want, err := ChecksumFor(checksums, name)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", name, got, want)
	}
	return nil
}

// archiveName is the release archive for a version and platform.
func archiveName(version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("tpom_%s_%s_%s%s", strings.TrimPrefix(version, "v"), goos, goarch, ext)
}

func download(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tpom")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than expected", url)
	}
	return data, nil
}

// extractBinary returns the tpom executable inside a release archive.
func extractBinary(archive []byte, goos string) ([]byte, error) {
	want := "tpom"
	if goos == "windows" {
		want = "tpom.exe"
	}
	const max = 200 << 20
	if goos == "windows" {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if filepath.Base(f.Name) == want {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(io.LimitReader(rc, max))
			}
		}
		return nil, errors.New("tpom.exe not found in the archive")
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, errors.New("tpom not found in the archive")
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == want {
			return io.ReadAll(io.LimitReader(tr, max))
		}
	}
}

// Run implements `tpom update`: prints what it does to out.
func Run(ctx context.Context, current string, out io.Writer) error {
	exe, err := executable()
	if err != nil {
		return err
	}
	if IsHomebrew(exe) {
		fmt.Fprintln(out, "tpom is installed with Homebrew. Update it with:\n\n  brew upgrade tpom")
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	tag, err := fetchLatest(ctx, http.DefaultClient, latestURL)
	if err != nil {
		return fmt.Errorf("looking up the latest release: %w", err)
	}
	if !IsDev(current) && !Newer(current, tag) {
		fmt.Fprintf(out, "tpom %s is up to date.\n", current)
		return nil
	}
	name := archiveName(tag, runtime.GOOS, runtime.GOARCH)
	base := "https://github.com/" + repo + "/releases/download/" + tag + "/"
	fmt.Fprintf(out, "Downloading %s...\n", name)
	archive, err := download(ctx, base+name, 200<<20)
	if err != nil {
		return err
	}
	sums, err := download(ctx, base+"checksums.txt", 1<<20)
	if err != nil {
		return err
	}
	if err := VerifyChecksum(archive, string(sums), name); err != nil {
		return err
	}
	bin, err := extractBinary(archive, runtime.GOOS)
	if err != nil {
		return err
	}
	if err := replaceExecutable(exe, bin); err != nil {
		return err
	}
	if path, err := cachePath(); err == nil {
		_ = os.Remove(path)
	}
	fmt.Fprintf(out, "Updated tpom to %s.\n", tag)
	return nil
}

// replaceExecutable puts bin in place of the file at exe. The new file is
// written beside it first, so a failure leaves the old tpom intact. On
// Windows a running exe cannot be overwritten but can be renamed.
func replaceExecutable(exe string, bin []byte) error {
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".tpom-update-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s (%v): run tpom update as a user who can, or download the release by hand", dir, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		_ = os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return fmt.Errorf("cannot replace %s: %w", exe, err)
		}
		if err := os.Rename(tmpName, exe); err != nil {
			_ = os.Rename(old, exe) // put the old one back
			return fmt.Errorf("cannot replace %s: %w", exe, err)
		}
		return nil
	}
	if err := os.Rename(tmpName, exe); err != nil {
		return fmt.Errorf("cannot replace %s: %w", exe, err)
	}
	return nil
}
