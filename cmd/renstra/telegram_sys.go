package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"renstra/internal/agent"
	"renstra/internal/config"
	"renstra/internal/dashboard"
)

type hookStreamWriter struct {
	onDelta func(string)
}

func (w *hookStreamWriter) Write(p []byte) (int, error) {
	if len(p) > 0 && w.onDelta != nil {
		w.onDelta(string(p))
	}
	return len(p), nil
}

var _ io.Writer = (*hookStreamWriter)(nil)

func (h *telegramHandler) applyConfigLive(updated *config.Config) {
	if updated == nil {
		return
	}
	h.mu.Lock()
	h.cfg = updated
	h.mu.Unlock()

	fb := buildFallbacks(updated)
	to := time.Duration(updated.Agent.MaxTurnTimeout)
	mi := updated.Agent.MaxIterations
	ac := updated.Agent.AutoCompaction()
	th := updated.Agent.Threshold()

	applyRunner := func(r *agent.Runner) {
		if r == nil {
			return
		}
		r.Fallbacks = fb
		if to > 0 {
			r.SetTurnTimeout(to)
		}
		if mi > 0 {
			r.SetMaxIters(mi)
		}
		r.SetAutoCompact(ac, th)
	}
	applyRunner(h.runner)
	h.mu.Lock()
	for _, cr := range h.chats {
		applyRunner(cr)
	}
	h.mu.Unlock()

	if h.bot != nil && updated.Telegram.GroupMode != "" {
		h.bot.SetGroupMode(updated.Telegram.GroupMode)
	}
}

func (h *telegramHandler) handleDoctorAction(ctx context.Context, chatID int64, arg string) (string, error) {
	sub := strings.ToLower(strings.TrimSpace(arg))
	if sub == "fix" || sub == "--fix" {
		updated, changes, err := config.FixDoctorConfig(h.cfg)
		if err != nil {
			return "", err
		}
		h.applyConfigLive(updated)
		if len(changes) == 0 {
			return "✅ Konfigurasi sudah sehat — tidak ada yang perlu diperbaiki.", nil
		}
		return "🛠️ **Auto-fix config berhasil** (backup: `config.yaml.bak`):\n• " + strings.Join(changes, "\n• "), nil
	}
	cr := h.runnerForChat(ctx, chatID)
	return buildDoctorReport(ctx, h.cfg, cr, h.store, h.runner.Memory, h.logHub, config.Home(), h.dashAddr), nil
}

func (h *telegramHandler) handleDashboardCmd(ctx context.Context, arg string) (string, error) {
	sub := strings.ToLower(strings.TrimSpace(arg))
	home := config.Home()
	repo, branch := "", ""
	if h.cfg != nil {
		repo = h.cfg.Dashboard.UIRepo
		branch = h.cfg.Dashboard.UIBranch
	}
	switch sub {
	case "sync":
		m, err := dashboard.SyncUI(ctx, home, repo, branch)
		if err != nil {
			return "", fmt.Errorf("gagal sync UI: %w", err)
		}
		if h.dashSrv != nil {
			h.dashSrv.ReloadUIFS()
		}
		return fmt.Sprintf("✨ **Web UI berhasil di-sync tanpa restart!**\n• Versi UI aktif: `%s` (API `v%d`)", m.UIVersion, dashboard.CurrentAPIVersion), nil
	case "reset":
		if err := dashboard.ResetSyncedUI(home); err != nil {
			return "", err
		}
		if h.dashSrv != nil {
			h.dashSrv.ReloadUIFS()
		}
		return "↩️ Web UI dikembalikan ke versi embedded bawaan binary.", nil
	}

	if h.dashAddr == "" {
		return "📊 Web Dashboard tidak aktif. Jalankan `renstra serve --dashboard-port 8080` atau `renstra dashboard`.", nil
	}
	var errCnt, warnCnt int64
	var buf int
	if h.logHub != nil {
		errCnt, warnCnt, buf = h.logHub.Counts()
	}
	return fmt.Sprintf("📊 **RENSTRA Web Dashboard**\n• **Listen:** `http://%s`\n• **Log Buffered:** %d entri (`ERROR`: %d, `WARN`: %d)\n• **Perintah:** `/dashboard sync` (update UI tanpa release binary) • `/dashboard reset`", h.dashAddr, buf, errCnt, warnCnt), nil
}

func (h *telegramHandler) handleJobsCmd(arg string) (string, error) {
	if h.jobMgr == nil {
		return "⚙️ Background job manager belum aktif.", nil
	}
	parts := strings.Fields(strings.TrimSpace(arg))
	if len(parts) >= 2 && (strings.EqualFold(parts[0], "stop") || strings.EqualFold(parts[0], "kill")) {
		info, err := h.jobMgr.Stop(parts[1])
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("🛑 Job `%s` dihentikan (status: `%s`).", info.ID, info.Status), nil
	}
	items := h.jobMgr.List()
	if len(items) == 0 {
		return "📋 Belum ada background job yang berjalan di sesi runtime ini.", nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "📋 **Background Jobs (%d):**\n", len(items))
	for _, it := range items {
		icon := "🟢"
		if it.Status == "done" {
			icon = "✅"
		} else if it.Status == "failed" || it.Status == "stopped" {
			icon = "🛑"
		}
		fmt.Fprintf(&b, "• %s `%s` [%s] pid=`%d` (%ds) — `%s`\n", icon, it.ID, it.Status, it.PID, it.ElapsedSec, it.Cmd)
	}
	b.WriteString("\nHentikan job dengan `/jobs stop <job_id>`.")
	return strings.TrimRight(b.String(), "\n"), nil
}

func (h *telegramHandler) runDashboardChatStream(ctx context.Context, chatID int64, prompt string, hooks dashboard.ChatStreamHooks) (string, error) {
	trimmed := strings.TrimSpace(prompt)
	if strings.HasPrefix(trimmed, "/") {
		return h.Handle(agent.WithUnattended(ctx), chatID, trimmed)
	}
	cr := h.runnerForChat(ctx, chatID)
	runCtx := agent.WithUnattended(ctx)
	if hooks.OnDelta != nil {
		runCtx = agent.WithStreamWriter(runCtx, &hookStreamWriter{onDelta: hooks.OnDelta})
	}
	if hooks.OnTool != nil {
		runCtx = agent.WithToolHook(runCtx, hooks.OnTool)
	}
	return cr.Run(runCtx, chatID, trimmed)
}
