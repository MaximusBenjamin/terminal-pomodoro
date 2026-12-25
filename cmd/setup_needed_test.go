package cmd

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// B38: the start asks whether setup is needed only until the server has said it
// is done, and waits at most 5 seconds for that.
func TestB38SetupCheckNeverHoldsTheStart(t *testing.T) {
	release := make(chan struct{})
	var mode atomic.Value // read by the server while the test goes on
	mode.Store("not done")
	client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case "hang":
			select {
			case <-release:
			case <-r.Context().Done():
			}
		case "not done":
			w.Write([]byte(`{"setup_done":false}`))
		default:
			w.Write([]byte(`{"setup_done":true}`))
		}
	})
	t.Cleanup(func() { close(release) })

	if !setupNeeded(client, out) {
		t.Error("setup not asked for an account that needs it")
	}
	mode.Store("hang")
	began := time.Now()
	if setupNeeded(client, out) {
		t.Error("setup asked without an answer")
	}
	if took := time.Since(began); took < 5*time.Second || took > 6*time.Second {
		t.Errorf("waited %v, want 5 s", took)
	}
	if out.String() != "Connecting…\nConnecting…\n" {
		t.Errorf("printed %q", out.String())
	}
	mode.Store("done")
	setupNeeded(client, out)
	mode.Store("hang")
	out.Reset()
	began = time.Now()
	if setupNeeded(client, out) || time.Since(began) > 100*time.Millisecond || out.Len() != 0 {
		t.Errorf("a set up account waited %v and printed %q", time.Since(began), out.String())
	}
}
