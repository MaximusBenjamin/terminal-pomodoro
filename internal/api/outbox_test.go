package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	outboxPathOverride = filepath.Join(t.TempDir(), "pending.json")
	t.Cleanup(func() { outboxPathOverride = "" })
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{baseURL: srv.URL, httpClient: &http.Client{Timeout: 2 * time.Second}}
}

func TestFailedSaveIsKeptAndRetried(t *testing.T) {
	var online atomic.Bool
	var posts atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !online.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Method == "GET" {
			w.Write([]byte("[]"))
			return
		}
		posts.Add(1)
		w.WriteHeader(http.StatusCreated)
	})

	if err := c.CreateSession(1, 25, 90*60, 65*60, true, time.Now()); err != ErrQueued {
		t.Fatalf("offline save: err = %v, want ErrQueued", err)
	}
	if n := PendingSessions(); n != 1 {
		t.Fatalf("pending = %d, want 1", n)
	}

	online.Store(true)
	n, err := c.FlushPendingSessions()
	if err != nil || n != 1 || posts.Load() != 1 {
		t.Fatalf("flush: n=%d err=%v posts=%d", n, err, posts.Load())
	}
	if n := PendingSessions(); n != 0 {
		t.Fatalf("pending after flush = %d, want 0", n)
	}
}

func TestRefusedSaveIsNotQueued(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"code":"23514"}`))
	})
	err := c.CreateSession(1, 25, 60, 0, false, time.Now())
	if err == nil || err == ErrQueued {
		t.Fatalf("err = %v, want the server's refusal", err)
	}
	if n := PendingSessions(); n != 0 {
		t.Fatalf("pending = %d, want 0", n)
	}
}

func TestFlushSkipsRowAlreadySaved(t *testing.T) {
	var posts atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte(`[{"id":7}]`)) // the earlier save did reach the server
			return
		}
		posts.Add(1)
		w.WriteHeader(http.StatusCreated)
	})
	if err := writeOutbox([]map[string]interface{}{{"habit_id": 1, "start_time": "2026-12-15T10:00:00+01:00"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.FlushPendingSessions(); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 0 || PendingSessions() != 0 {
		t.Fatalf("posts=%d pending=%d, want 0 and 0", posts.Load(), PendingSessions())
	}
}
