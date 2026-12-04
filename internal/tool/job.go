package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// BgJobInfo describes one background shell job managed by JobManager.
type BgJobInfo struct {
	ID         string `json:"id"`
	ChatID     int64  `json:"chat_id"`
	Cmd        string `json:"cmd"`
	PID        int    `json:"pid"`
	Status     string `json:"status"` // "running", "done", "failed", "stopped"
	ExitCode   int    `json:"exit_code"`
	LogPath    string `json:"log_path"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	ElapsedSec int64  `json:"elapsed_sec"`
}

type bgJobEntry struct {
	mu         sync.Mutex
	id         string
	chatID     int64
	cmdStr     string
	logPath    string
	pid        int
	status     string
	exitCode   int
	startedAt  time.Time
	finishedAt time.Time
	cancel     context.CancelFunc
	proc       *os.Process
}

func (e *bgJobEntry) snapshot() BgJobInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	end := e.finishedAt
	if end.IsZero() {
		end = time.Now()
	}
	fin := ""
	if !e.finishedAt.IsZero() {
		fin = e.finishedAt.UTC().Format(time.RFC3339)
	}
	return BgJobInfo{
		ID:         e.id,
		ChatID:     e.chatID,
		Cmd:        e.cmdStr,
		PID:        e.pid,
		Status:     e.status,
		ExitCode:   e.exitCode,
		LogPath:    e.logPath,
		StartedAt:  e.startedAt.UTC().Format(time.RFC3339),
		FinishedAt: fin,
		ElapsedSec: int64(end.Sub(e.startedAt).Seconds()),
	}
}

// JobManager launches and tracks detached background commands under workspace/tmp/jobs.
type JobManager struct {
	cwd        string
	extraEnv   []string
	onComplete func(chatID int64, info BgJobInfo, tail string)

	mu   sync.Mutex
	jobs map[string]*bgJobEntry
	seq  atomic.Int64
}

func NewJobManager(cwd string, onComplete func(chatID int64, info BgJobInfo, tail string)) *JobManager {
	return &JobManager{
		cwd:        cwd,
		onComplete: onComplete,
		jobs:       map[string]*bgJobEntry{},
	}
}

func (m *JobManager) List() []BgJobInfo {
	m.mu.Lock()
	entries := make([]*bgJobEntry, 0, len(m.jobs))
	for _, e := range m.jobs {
		entries = append(entries, e)
	}
	m.mu.Unlock()

	out := make([]BgJobInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.snapshot())
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Status == "running") != (out[j].Status == "running") {
			return out[i].Status == "running"
		}
		return out[i].StartedAt > out[j].StartedAt
	})
	return out
}

func (m *JobManager) Start(chatID int64, command string, notify bool) (BgJobInfo, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return BgJobInfo{}, errors.New("cmd wajib diisi")
	}
	jobsDir := filepath.Join(m.cwd, "tmp", "jobs")
	if m.cwd == "" {
		jobsDir = filepath.Join(os.TempDir(), "renstra-jobs")
	}
	if err := os.MkdirAll(jobsDir, 0o755); err != nil {
		return BgJobInfo{}, err
	}
	seq := m.seq.Add(1)
	id := fmt.Sprintf("job-%d-%d", time.Now().Unix()%100000, seq)
	logPath := filepath.Join(jobsDir, id+".log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return BgJobInfo{}, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	cmd.Dir = m.cwd
	cmd.Env = buildCleanEnv(m.extraEnv)
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	if err := cmd.Start(); err != nil {
		cancel()
		_ = logFile.Close()
		return BgJobInfo{}, err
	}

	entry := &bgJobEntry{
		id:        id,
		chatID:    chatID,
		cmdStr:    command,
		logPath:   logPath,
		pid:       cmd.Process.Pid,
		status:    "running",
		startedAt: time.Now(),
		cancel:    cancel,
		proc:      cmd.Process,
	}
	m.mu.Lock()
	m.jobs[id] = entry
	if len(m.jobs) > 100 {
		m.pruneFinishedLocked()
	}
	m.mu.Unlock()

	go func() {
		defer logFile.Close()
		defer cancel()
		waitErr := cmd.Wait()
		entry.mu.Lock()
		entry.finishedAt = time.Now()
		if entry.status == "stopped" {
			// Preserve explicit stopped state.
		} else if waitErr != nil {
			entry.status = "failed"
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				entry.exitCode = exitErr.ExitCode()
			} else {
				entry.exitCode = -1
			}
		} else {
			entry.status = "done"
			entry.exitCode = 0
		}
		entry.mu.Unlock()

		if notify && m.onComplete != nil && chatID != 0 {
			m.onComplete(chatID, entry.snapshot(), tailLines(logPath, 20, 3000))
		}
	}()

	return entry.snapshot(), nil
}

func (m *JobManager) pruneFinishedLocked() {
	var old []BgJobInfo
	for _, e := range m.jobs {
		s := e.snapshot()
		if s.Status != "running" {
			old = append(old, s)
		}
	}
	sort.Slice(old, func(i, j int) bool { return old[i].StartedAt < old[j].StartedAt })
	for i := 0; i < len(old) && len(m.jobs) > 80; i++ {
		delete(m.jobs, old[i].ID)
	}
}

func (m *JobManager) Get(id string) (BgJobInfo, bool) {
	m.mu.Lock()
	e := m.jobs[strings.TrimSpace(id)]
	m.mu.Unlock()
	if e == nil {
		return BgJobInfo{}, false
	}
	return e.snapshot(), true
}

func (m *JobManager) Stop(id string) (BgJobInfo, error) {
	m.mu.Lock()
	e := m.jobs[strings.TrimSpace(id)]
	m.mu.Unlock()
	if e == nil {
		return BgJobInfo{}, fmt.Errorf("job %q tidak ditemukan", id)
	}
	e.mu.Lock()
	if e.status != "running" {
		e.mu.Unlock()
		return e.snapshot(), nil
	}
	e.status = "stopped"
	cancel := e.cancel
	proc := e.proc
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if proc != nil {
		_ = proc.Kill()
	}
	return e.snapshot(), nil
}

func tailLines(path string, maxLines, maxBytes int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if maxBytes > 0 && len(raw) > maxBytes {
		raw = raw[len(raw)-maxBytes:]
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\r\n"), "\n")
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// Job exposes JobManager as an agent tool for detached long-running commands.
type Job struct {
	mgr *JobManager
}

func NewJob(mgr *JobManager) *Job { return &Job{mgr: mgr} }

func (t *Job) Name() string { return "job" }
func (t *Job) Description() string {
	return "Menjalankan & memantau perintah lama di background tanpa blocking timeout turn. action=start|status|tail|list|stop. Untuk proses >30 detik, gunakan job start alih-alih sleep di terminal; hasil selesai dikirim otomatis ke chat bila notify=true."
}
func (t *Job) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["start","status","tail","list","stop"]},"cmd":{"type":"string","description":"perintah shell (untuk start)"},"id":{"type":"string","description":"ID job (untuk status|tail|stop)"},"lines":{"type":"integer","description":"jumlah baris log untuk tail (default 40)"},"notify":{"type":"boolean","description":"kirim notifikasi Telegram saat selesai (default true)"}},"required":["action"]}`)
}
func (t *Job) Danger() bool { return true }

func (t *Job) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	if t.mgr == nil {
		return "", errors.New("job manager tidak tersedia")
	}
	var in struct {
		Action string `json:"action"`
		Cmd    string `json:"cmd"`
		ID     string `json:"id"`
		Lines  int    `json:"lines"`
		Notify *bool  `json:"notify"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", fmt.Errorf("argumen job tidak valid: %w", err)
	}
	switch in.Action {
	case "start":
		notify := true
		if in.Notify != nil {
			notify = *in.Notify
		}
		info, err := t.mgr.Start(ChatIDFrom(ctx), in.Cmd, notify)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("job background dimulai: id=%s pid=%d log=%s (notifikasi selesai: %v)", info.ID, info.PID, info.LogPath, notify), nil
	case "status":
		info, ok := t.mgr.Get(in.ID)
		if !ok {
			return "", fmt.Errorf("job %q tidak ditemukan", in.ID)
		}
		tail := tailLines(info.LogPath, 20, 4096)
		return fmt.Sprintf("id=%s status=%s pid=%d exit=%d elapsed=%ds log=%s\n--- tail ---\n%s", info.ID, info.Status, info.PID, info.ExitCode, info.ElapsedSec, info.LogPath, tail), nil
	case "tail":
		info, ok := t.mgr.Get(in.ID)
		if !ok {
			return "", fmt.Errorf("job %q tidak ditemukan", in.ID)
		}
		n := in.Lines
		if n <= 0 || n > 200 {
			n = 40
		}
		out := tailLines(info.LogPath, n, 16*1024)
		if out == "" {
			return fmt.Sprintf("(%s masih kosong; status=%s)", info.ID, info.Status), nil
		}
		return out, nil
	case "list":
		items := t.mgr.List()
		if len(items) == 0 {
			return "(belum ada background job pada sesi runtime ini)", nil
		}
		var b strings.Builder
		for _, it := range items {
			fmt.Fprintf(&b, "- %s [%s] pid=%d %ds: %s\n", it.ID, it.Status, it.PID, it.ElapsedSec, it.Cmd)
		}
		return strings.TrimRight(b.String(), "\n"), nil
	case "stop":
		info, err := t.mgr.Stop(in.ID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("job %s dihentikan (status=%s)", info.ID, info.Status), nil
	default:
		return "", fmt.Errorf("action job tidak dikenal: %q", in.Action)
	}
}
