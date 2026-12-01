package common

import (
	"testing"
	"time"
)

func TestLiveElapsed(t *testing.T) {
	base := time.Date(2026, 6, 23, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		ls   LiveState
		now  time.Time
		want int
	}{
		{
			name: "running derives from anchor",
			ls:   LiveState{State: "running", StartedAt: base, ElapsedBaseSeconds: 0},
			now:  base.Add(90 * time.Second),
			want: 90,
		},
		{
			name: "running adds the base elapsed from before the pause",
			ls:   LiveState{State: "overtime", StartedAt: base, ElapsedBaseSeconds: 600},
			now:  base.Add(30 * time.Second),
			want: 630,
		},
		{
			name: "paused is frozen at base regardless of wall time",
			ls:   LiveState{State: "paused", ElapsedBaseSeconds: 300},
			now:  base.Add(time.Hour),
			want: 300,
		},
		{
			name: "negative drift clamps to base",
			ls:   LiveState{State: "running", StartedAt: base.Add(10 * time.Second), ElapsedBaseSeconds: 5},
			now:  base, // now is before startedAt (clock skew)
			want: 5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.ls.LiveElapsed(tt.now); got != tt.want {
				t.Errorf("LiveElapsed() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestIsStale(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name string
		ls   LiveState
		want bool
	}{
		{"fresh running", LiveState{State: "running", UpdatedAt: now.Add(-10 * time.Second)}, false},
		{"old running is stale", LiveState{State: "running", UpdatedAt: now.Add(-200 * time.Second)}, true},
		{"old overtime is stale", LiveState{State: "overtime", UpdatedAt: now.Add(-200 * time.Second)}, true},
		{"paused never stale", LiveState{State: "paused", UpdatedAt: now.Add(-time.Hour)}, false},
		{"idle never stale", LiveState{State: "idle", UpdatedAt: now.Add(-time.Hour)}, false},
		{"missing timestamp not stale", LiveState{State: "running"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.ls.IsStale(); got != tt.want {
				t.Errorf("IsStale() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsActiveRun(t *testing.T) {
	now := time.Now()
	if (LiveState{Active: false, State: "running", UpdatedAt: now}).IsActiveRun() {
		t.Error("inactive row should not be an active run")
	}
	if (LiveState{Active: true, State: "idle", UpdatedAt: now}).IsActiveRun() {
		t.Error("idle row should not be an active run")
	}
	if (LiveState{Active: true, State: "running", UpdatedAt: now.Add(-200 * time.Second)}).IsActiveRun() {
		t.Error("stale row should not be an active run")
	}
	if !(LiveState{Active: true, State: "running", UpdatedAt: now}).IsActiveRun() {
		t.Error("fresh active running row should be an active run")
	}
	if !(LiveState{Active: true, State: "paused", UpdatedAt: now.Add(-time.Hour)}).IsActiveRun() {
		t.Error("paused row should be an active run (frozen, never stale)")
	}
}
