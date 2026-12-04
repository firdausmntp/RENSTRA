package cron

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"renstra/internal/store"
)

func TestNormalizeAndNextAfterExtendedSchedules(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, loc)

	normIn, nextIn, err := NormalizeSchedule("@in 15m", now, loc)
	if err != nil {
		t.Fatalf("@in failed: %v", err)
	}
	if !strings.HasPrefix(normIn, "@once ") || !nextIn.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("unexpected @in result: %q %v", normIn, nextIn)
	}

	normAt, nextAt, err := NormalizeSchedule("@at 2026-12-05 07:30", now, loc)
	if err != nil {
		t.Fatalf("@at failed: %v", err)
	}
	if !strings.HasPrefix(normAt, "@once ") || nextAt.Hour() != 7 || nextAt.Minute() != 30 {
		t.Fatalf("unexpected @at result: %q %v", normAt, nextAt)
	}

	nextEvery, err := NextAfter("@every 20m", now, loc)
	if err != nil {
		t.Fatalf("@every failed: %v", err)
	}
	if !nextEvery.Equal(now.Add(20 * time.Minute)) {
		t.Fatalf("expected +20m, got %v", nextEvery)
	}

	if _, _, err := NormalizeSchedule("@in 10s", now, loc); err == nil {
		t.Fatalf("expected error for @in < 1m")
	}
	if _, err := NextAfter("@every 30s", now, loc); err == nil {
		t.Fatalf("expected error for @every < 1m")
	}
}

func TestRunAutoDisablesOnceJob(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	due := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	sched := "@once " + due
	id, err := st.AddJob(context.Background(), 101, sched, "ping once")
	if err != nil {
		t.Fatalf("AddJob: %v", err)
	}
	if _, err := st.DB().Exec(`UPDATE jobs SET next_run_at = ? WHERE id = ?`, due, id); err != nil {
		t.Fatalf("seed next_run_at: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	fired := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Run(ctx, st, time.UTC, func(_ context.Context, j Job) {
			fired++
			cancel()
		}, 20*time.Millisecond)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatalf("timed out waiting for @once cron job")
	}

	if fired != 1 {
		t.Fatalf("expected 1 fire, got %d", fired)
	}
	var enabled int
	if err := st.DB().QueryRow(`SELECT enabled FROM jobs WHERE id = ?`, id).Scan(&enabled); err != nil {
		t.Fatalf("query enabled: %v", err)
	}
	if enabled != 0 {
		t.Fatalf("expected @once job to auto-disable after execution, got enabled=%d", enabled)
	}
}
