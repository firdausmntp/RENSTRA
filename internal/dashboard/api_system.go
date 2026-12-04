package dashboard

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"renstra/internal/config"
)

func (s *Server) handleUIStatus(w http.ResponseWriter, r *http.Request) {
	repo, branch := "", ""
	autoSync := false
	if s.opts.Config != nil {
		repo = s.opts.Config.Dashboard.UIRepo
		branch = s.opts.Config.Dashboard.UIBranch
		autoSync = s.opts.Config.Dashboard.AutoSyncEnabled()
	}
	remote := r.URL.Query().Get("remote") == "1" || r.URL.Query().Get("remote") == "true"
	st := CheckUIStatus(r.Context(), s.opts.HomeDir, s.embeddedUI, repo, branch, remote)
	writeJSON(w, http.StatusOK, map[string]any{
		"ui_source":        st.UISource,
		"ui_version":       st.UIVersion,
		"remote_version":   st.RemoteVersion,
		"remote_branch":    st.RemoteBranch,
		"update_available": st.UpdateAvailable,
		"compatible":       st.Compatible,
		"auto_sync_ui":     autoSync,
		"error":            st.Error,
	})
}

func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	if s.opts.GetDoctor == nil {
		writeJSON(w, http.StatusOK, DoctorReport{Version: s.opts.Version})
		return
	}
	rep := s.opts.GetDoctor(r.Context())
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleDoctorFix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if s.opts.FixDoctor == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "doctor fix tidak tersedia"})
		return
	}
	changes, err := s.opts.FixDoctor()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if fresh, ferr := config.Load(); ferr == nil {
		s.opts.Config = fresh
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "changes": changes})
}

func (s *Server) handleRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.opts.Config
	if cfg == nil {
		cfg, _ = config.Load()
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, config.ExtractRuntimeSettings(cfg))
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET or POST required"})
		return
	}
	var req config.RuntimeSettings
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	updated, err := config.UpdateRuntimeSettings(req, cfg)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.opts.Config = updated
	if s.opts.ReloadConfig != nil {
		s.opts.ReloadConfig(updated)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"settings": config.ExtractRuntimeSettings(updated),
	})
}

func (s *Server) handleBgJobsList(w http.ResponseWriter, _ *http.Request) {
	if s.opts.ListBgJobs == nil {
		writeJSON(w, http.StatusOK, map[string]any{"jobs": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": s.opts.ListBgJobs()})
}

func (s *Server) handleBgJobsStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if s.opts.StopBgJob == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "job manager tidak tersedia"})
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.ID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "job id wajib diisi"})
		return
	}
	job, err := s.opts.StopBgJob(strings.TrimSpace(req.ID))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
}

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		ChatID int64  `json:"chat_id"`
		Prompt string `json:"prompt"`
		Model  string `json:"model"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Prompt) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "prompt wajib diisi"})
		return
	}
	if req.ChatID == 0 {
		req.ChatID = 1
	}
	runnerFn := s.opts.RunChatStream
	if runnerFn == nil && s.opts.RunChat == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "chat runner belum aktif di mode ini"})
		return
	}
	prompt := strings.TrimSpace(req.Prompt)
	modelRef := strings.TrimSpace(req.Model)
	if modelRef != "" && !strings.HasPrefix(strings.ToLower(prompt), "/model") && s.opts.SwitchChatModel != nil {
		if err := s.opts.SwitchChatModel(r.Context(), req.ChatID, modelRef); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "gagal ganti model: " + err.Error()})
			return
		}
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	var mu sync.Mutex
	emit := func(event string, payload any) {
		b, err := json.Marshal(payload)
		if err != nil {
			return
		}
		mu.Lock()
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		flusher.Flush()
		mu.Unlock()
	}

	emit("status", map[string]any{"phase": "starting"})
	var reply string
	var err error
	if runnerFn != nil {
		reply, err = runnerFn(r.Context(), req.ChatID, prompt, ChatStreamHooks{
			OnDelta: func(delta string) { emit("delta", map[string]any{"text": delta}) },
			OnTool:  func(name, args string) { emit("tool", map[string]any{"name": name, "args": args}) },
		})
	} else {
		reply, err = s.opts.RunChat(r.Context(), req.ChatID, prompt)
	}
	if err != nil {
		emit("error", map[string]any{"error": err.Error()})
		return
	}
	emit("done", map[string]any{"ok": true, "chat_id": req.ChatID, "model": modelRef, "reply": reply})
}
