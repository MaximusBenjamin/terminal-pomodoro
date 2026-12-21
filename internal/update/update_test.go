package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		cur, latest string
		want        bool
	}{
		{"1.2.3", "v1.2.4", true},
		{"v1.2.3", "1.2.3", false},
		{"1.2.3", "1.2.2", false},
		{"1.9.0", "1.10.0", true},
		{"1.10.0", "1.9.0", false},
		{"0.9.9", "1.0.0", true},
		{"1.2.3-rc1", "1.2.3", false},
		{"dev", "1.0.0", false},
		{"1.0.0", "garbage", false},
		{"", "1.0.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.cur, c.latest); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.cur, c.latest, got, c.want)
		}
	}
}

func TestIsHomebrew(t *testing.T) {
	yes := []string{
		"/opt/homebrew/Cellar/tpom/1.2.3/bin/tpom",
		"/usr/local/Cellar/tpom/1.2.3/bin/tpom",
		"/home/linuxbrew/.linuxbrew/Cellar/tpom/1.2.3/bin/tpom",
	}
	no := []string{"/usr/local/bin/tpom", "/home/me/go/bin/tpom", `C:\Users\me\AppData\Local\Programs\tpom\tpom.exe`}
	for _, p := range yes {
		if !IsHomebrew(p) {
			t.Errorf("IsHomebrew(%q) = false", p)
		}
	}
	for _, p := range no {
		if IsHomebrew(p) {
			t.Errorf("IsHomebrew(%q) = true", p)
		}
	}
}

func TestVerifyChecksum(t *testing.T) {
	data := []byte("archive bytes")
	sum := sha256.Sum256(data)
	h := hex.EncodeToString(sum[:])
	sums := "deadbeef  other.tar.gz\n" + h + "  tpom_1.0.0_linux_amd64.tar.gz\n"
	if err := VerifyChecksum(data, sums, "tpom_1.0.0_linux_amd64.tar.gz"); err != nil {
		t.Errorf("good checksum rejected: %v", err)
	}
	if err := VerifyChecksum([]byte("tampered"), sums, "tpom_1.0.0_linux_amd64.tar.gz"); err == nil {
		t.Error("tampered archive accepted")
	}
	if err := VerifyChecksum(data, sums, "missing.zip"); err == nil {
		t.Error("unlisted file accepted")
	}
}

func TestBannerDev(t *testing.T) {
	if Banner("dev", "9.9.9") != "" || Banner("", "9.9.9") != "" {
		t.Error("dev build shows the banner")
	}
	if Banner("1.0.0", "1.0.0") != "" {
		t.Error("banner for the same version")
	}
	if Banner("1.0.0", "v1.1.0") == "" {
		t.Error("no banner for a newer version")
	}
}

func TestCheckCachesForADay(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`{"tag_name":"v2.0.0"}`))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "c.json")
	now := time.Now()
	if got := check(context.Background(), path, srv.URL, srv.Client(), now); got != "v2.0.0" {
		t.Fatalf("got %q", got)
	}
	if got := check(context.Background(), path, srv.URL, srv.Client(), now.Add(time.Hour)); got != "v2.0.0" || hits.Load() != 1 {
		t.Errorf("second check within a day asked again (hits=%d)", hits.Load())
	}
	check(context.Background(), path, srv.URL, srv.Client(), now.Add(25*time.Hour))
	if hits.Load() != 2 {
		t.Errorf("check after a day did not ask again (hits=%d)", hits.Load())
	}
}

func TestCheckSilentOnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) }))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "c.json")
	if got := check(context.Background(), path, srv.URL, srv.Client(), time.Now()); got != "" {
		t.Errorf("got %q on error", got)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("error result was cached")
	}
}
