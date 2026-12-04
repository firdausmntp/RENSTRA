package dashboard

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"renstra/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCompareUIVersionAndBestRemoteManifest(t *testing.T) {
	if CompareUIVersion("1.5.0", "1.4.6") <= 0 {
		t.Fatalf("expected 1.5.0 > 1.4.6")
	}
	if CompareUIVersion("v1.5.0", "1.5.0") != 0 {
		t.Fatalf("expected equal versions")
	}
	if CompareUIVersion("1.4.9", "1.5.0") >= 0 {
		t.Fatalf("expected 1.4.9 < 1.5.0")
	}

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			u := req.URL.String()
			body := `{"ui_version":"1.4.6","min_api_version":1,"max_api_version":1,"files":["index.html"]}`
			if strings.Contains(u, "/feat/core-agent/") {
				body = `{"ui_version":"1.5.2","min_api_version":1,"max_api_version":2,"files":["index.html"]}`
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	_, pickedBranch, m, _, err := fetchBestRemoteManifest(context.Background(), client, "firdausmntp/RENSTRA", "")
	if err != nil {
		t.Fatalf("fetchBestRemoteManifest error: %v", err)
	}
	if pickedBranch != "feat/core-agent" || m.UIVersion != "1.5.2" {
		t.Fatalf("expected feat/core-agent 1.5.2, got branch=%q ver=%q", pickedBranch, m.UIVersion)
	}
}

func TestSystemEndpointsDoctorConfigJobsAndChatStream(t *testing.T) {
	home := t.TempDir()
	t.Setenv("RENSTRA_HOME", home)

	var lastReload *config.Config
	srv, err := New(Options{
		HomeDir: home,
		Version: "v1.5.0-test",
		GetDoctor: func(context.Context) DoctorReport {
			return DoctorReport{
				Version:      "v1.5.0-test",
				FixableCount: 1,
				Warnings:     []string{"legacy timeout"},
				Checks:       []DoctorCheckItem{{Key: "timeout", Label: "Timeout", Value: "10m", Status: "warn"}},
			}
		},
		FixDoctor: func() ([]string, error) {
			return []string{"max_turn_timeout: 10m -> 30m0s"}, nil
		},
		ReloadConfig: func(cfg *config.Config) { lastReload = cfg },
		ListBgJobs: func() any {
			return []map[string]any{{"id": "job-1", "status": "running"}}
		},
		StopBgJob: func(id string) (any, error) {
			return map[string]any{"id": id, "status": "stopped"}, nil
		},
		RunChatStream: func(_ context.Context, _ int64, prompt string, hooks ChatStreamHooks) (string, error) {
			hooks.OnTool("terminal", "echo hi")
			hooks.OnDelta("Halo ")
			hooks.OnDelta(prompt)
			return "Halo " + prompt, nil
		},
	})
	if err != nil {
		t.Fatalf("New server: %v", err)
	}

	// GET /api/doctor
	rec := httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/doctor", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"fixable_count":1`) {
		t.Fatalf("unexpected /api/doctor response: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/doctor/fix
	rec = httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/doctor/fix", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "30m0s") {
		t.Fatalf("unexpected /api/doctor/fix: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/config + GET /api/config
	cfgBody := `{"max_turn_timeout":"40m","max_iterations":90,"compact_threshold":0.75,"auto_compact":true,"auto_sync_ui":false,"group_mode":"mention"}`
	rec = httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(cfgBody)))
	if rec.Code != http.StatusOK || lastReload == nil || lastReload.Agent.MaxIterations != 90 {
		t.Fatalf("unexpected POST /api/config: %d %s", rec.Code, rec.Body.String())
	}

	// GET /api/jobs & POST /api/jobs/stop
	rec = httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/jobs", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "job-1") {
		t.Fatalf("unexpected /api/jobs: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/jobs/stop", strings.NewReader(`{"id":"job-1"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "stopped") {
		t.Fatalf("unexpected /api/jobs/stop: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/chat/stream
	rec = httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/chat/stream", bytes.NewBufferString(`{"chat_id":1,"prompt":"RENSTRA"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected /api/chat/stream status: %d %s", rec.Code, rec.Body.String())
	}
	sse := rec.Body.String()
	if !strings.Contains(sse, "event: tool") || !strings.Contains(sse, "event: delta") || !strings.Contains(sse, "event: done") {
		t.Fatalf("missing SSE events in response: %s", sse)
	}
	var statusPayload UIStatus
	rec = httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ui/status", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &statusPayload); err != nil || statusPayload.UIVersion == "" {
		t.Fatalf("unexpected /api/ui/status: %d %s err=%v", rec.Code, rec.Body.String(), err)
	}
}
