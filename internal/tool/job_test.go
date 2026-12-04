package tool

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestJobManagerLifecycleAndTool(t *testing.T) {
	ws := t.TempDir()
	var mu sync.Mutex
	var completed []BgJobInfo
	var completedTail string
	doneCh := make(chan struct{}, 2)

	mgr := NewJobManager(ws, func(chatID int64, info BgJobInfo, tail string) {
		mu.Lock()
		completed = append(completed, info)
		completedTail = tail
		mu.Unlock()
		select {
		case doneCh <- struct{}{}:
		default:
		}
	})
	jt := NewJob(mgr)
	if !jt.Danger() {
		t.Fatalf("job tool must report Danger() == true")
	}

	ctx := WithChatID(context.Background(), 42)
	startArgs, _ := json.Marshal(map[string]any{
		"action": "start",
		"cmd":    "echo bg_job_ok",
		"notify": true,
	})
	out, err := jt.Execute(ctx, startArgs)
	if err != nil {
		t.Fatalf("job start failed: %v", err)
	}
	if !strings.Contains(out, "id=job-") {
		t.Fatalf("unexpected start output: %q", out)
	}

	select {
	case <-doneCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for background job callback")
	}

	mu.Lock()
	if len(completed) != 1 || completed[0].Status != "done" || completed[0].ExitCode != 0 {
		t.Fatalf("unexpected completed info: %+v", completed)
	}
	if !strings.Contains(completedTail, "bg_job_ok") {
		t.Fatalf("expected log tail to contain output, got %q", completedTail)
	}
	jobID := completed[0].ID
	logPath := completed[0].LogPath
	mu.Unlock()

	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("expected job log file at %s: %v", logPath, err)
	}

	listOut, err := jt.Execute(ctx, json.RawMessage(`{"action":"list"}`))
	if err != nil || !strings.Contains(listOut, jobID) {
		t.Fatalf("list failed: out=%q err=%v", listOut, err)
	}
	statusArgs, _ := json.Marshal(map[string]any{"action": "status", "id": jobID})
	statusOut, err := jt.Execute(ctx, statusArgs)
	if err != nil || !strings.Contains(statusOut, "status=done") {
		t.Fatalf("status failed: out=%q err=%v", statusOut, err)
	}
	tailArgs, _ := json.Marshal(map[string]any{"action": "tail", "id": jobID, "lines": 10})
	tailOut, err := jt.Execute(ctx, tailArgs)
	if err != nil || !strings.Contains(tailOut, "bg_job_ok") {
		t.Fatalf("tail failed: out=%q err=%v", tailOut, err)
	}
}

func TestJobManagerStopRunningJob(t *testing.T) {
	ws := t.TempDir()
	mgr := NewJobManager(ws, nil)

	sleepCmd := "sleep 15"
	if runtime.GOOS == "windows" {
		sleepCmd = "ping -n 15 127.0.0.1 >nul"
	}
	info, err := mgr.Start(1, sleepCmd, false)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if info.Status != "running" {
		t.Fatalf("expected running, got %s", info.Status)
	}

	stopped, err := mgr.Stop(info.ID)
	if err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if stopped.Status != "stopped" {
		t.Fatalf("expected stopped, got %s", stopped.Status)
	}
}
