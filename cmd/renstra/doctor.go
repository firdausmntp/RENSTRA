package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"renstra/internal/agent"
	"renstra/internal/config"
	"renstra/internal/dashboard"
	"renstra/internal/memory"
	"renstra/internal/store"
)

func doctorCmd(args []string, out io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fix := false
	for _, a := range args {
		if a == "--fix" || a == "-f" || strings.EqualFold(a, "fix") {
			fix = true
		}
	}
	if fix {
		updated, changes, ferr := config.FixDoctorConfig(cfg)
		if ferr != nil {
			return ferr
		}
		cfg = updated
		if len(changes) > 0 {
			fmt.Fprintf(out, "🛠️ Auto-fix diterapkan (backup: config.yaml.bak):\n")
			for _, c := range changes {
				fmt.Fprintf(out, "  • %s\n", c)
			}
			fmt.Fprintln(out)
		} else {
			fmt.Fprintln(out, "✅ Tidak ada config yang perlu diperbaiki.")
		}
	}

	home := config.Home()
	st, _ := store.Open(filepath.Join(home, "state.db"))
	if st != nil {
		defer st.Close()
	}
	mem, _ := memory.Open(filepath.Join(home, "memory"))
	dashAddr, dashEnabled := cfg.DashboardListenAddr(0, "")
	if !dashEnabled {
		dashAddr = ""
	}
	report := buildDoctorReport(context.Background(), cfg, nil, st, mem, nil, home, dashAddr)
	_, err = fmt.Fprintln(out, report)
	return err
}

func buildStructuredDoctor(
	ctx context.Context,
	cfg *config.Config,
	cr *agent.Runner,
	st *store.Store,
	mem *memory.Store,
	logHub *dashboard.LogHub,
	home, dashAddr string,
) dashboard.DoctorReport {
	rep := dashboard.DoctorReport{Version: version}
	add := func(key, label, val, status, hint string) {
		rep.Checks = append(rep.Checks, dashboard.DoctorCheckItem{
			Key: key, Label: label, Value: val, Status: status, Hint: hint,
		})
	}

	maxIters := 80
	turnTO := 30 * time.Minute
	modelName := "(belum diset)"
	ctxWin := 128000
	if cfg != nil {
		if cfg.Agent.MaxIterations > 0 {
			maxIters = cfg.Agent.MaxIterations
		}
		if cfg.Agent.MaxTurnTimeout > 0 {
			turnTO = time.Duration(cfg.Agent.MaxTurnTimeout)
		}
		if cfg.DefaultModel != "" {
			modelName = cfg.DefaultModel
		}
	}
	if cr != nil {
		if cr.MaxIters > 0 {
			maxIters = cr.MaxIters
		}
		if cr.TurnTimeout > 0 {
			turnTO = cr.TurnTimeout
		}
		if m := cr.GetModel(); m != "" {
			modelName = m
		}
		if cr.ContextWindow > 0 {
			ctxWin = cr.ContextWindow
		}
	}

	add("model", "Active Model", fmt.Sprintf("%s (ctx %d)", modelName, ctxWin), "ok", "")

	toStatus := "ok"
	if turnTO <= 15*time.Minute {
		toStatus = "warn"
		rep.FixableCount++
		w := fmt.Sprintf("`max_turn_timeout` masih `%s` — naikkan ke `30m`/`60m` (`/doctor fix` atau `/config turn_timeout 30m`) agar tugas panjang tidak mudah timeout.", turnTO)
		rep.Warnings = append(rep.Warnings, w)
	}
	add("turn_timeout", "Turn Timeout", turnTO.String(), toStatus, "Recommended >= 30m")

	iterStatus := "ok"
	if maxIters < 60 {
		iterStatus = "warn"
		rep.FixableCount++
		w := fmt.Sprintf("`max_iterations` masih `%d` — disarankan minimal `80` untuk tugas long-horizon.", maxIters)
		rep.Warnings = append(rep.Warnings, w)
	}
	add("max_iterations", "Max Iterations", fmt.Sprintf("%d", maxIters), iterStatus, "Recommended >= 80")

	if cfg != nil {
		missingKeys := 0
		for _, p := range cfg.Providers {
			if strings.TrimSpace(p.APIKey) == "" && strings.TrimSpace(p.APIKeyEnv) != "" && os.Getenv(p.APIKeyEnv) == "" {
				if !strings.EqualFold(p.Kind, "ollama") {
					missingKeys++
				}
			}
		}
		pStatus := "ok"
		if missingKeys > 0 {
			pStatus = "error"
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%d provider tidak memiliki API key di environment/`.env`.", missingKeys))
		}
		fbNote := fmt.Sprintf("%d accounts · %d fallbacks", len(cfg.Providers), len(cfg.Fallbacks))
		if cfg.SmartFallbackEnabled() {
			fbNote += " (Smart ON)"
		}
		add("providers", "Providers & Fallbacks", fbNote, pStatus, "")
	}

	if cr != nil {
		unhealthy := 0
		for _, stItem := range cr.FallbackStatus() {
			if stItem.CooldownLeft > 0 {
				unhealthy++
			}
		}
		if unhealthy > 0 {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%d target model sedang cooldown circuit-breaker (cek `/fallback`).", unhealthy))
			add("circuit_breaker", "Fallback Circuit Breaker", fmt.Sprintf("%d in cooldown", unhealthy), "warn", "")
		}
	}

	if mem != nil {
		snap := mem.Snapshot()
		mLim, uLim, sLim := mem.AllLimits()
		mLen := utf8.RuneCountInString(snap.Memory)
		uLen := utf8.RuneCountInString(snap.User)
		sLen := utf8.RuneCountInString(snap.Soul)
		mStatus := "ok"
		if mLim > 0 && float64(mLen)/float64(mLim) >= 0.85 {
			mStatus = "warn"
			rep.Warnings = append(rep.Warnings, "`MEMORY.md` sudah >85% penuh — pindahkan fakta teknis panjang ke Smart Memory (`memory action=remember`).")
		}
		if uLim > 0 && float64(uLen)/float64(uLim) >= 0.85 {
			mStatus = "warn"
			rep.Warnings = append(rep.Warnings, "`USER.md` sudah >85% penuh — rapikan atau naikkan batas via `/memory limit`.")
		}
		add("memory", "Memory & Profile Quota", fmt.Sprintf("SOUL %d/%d · MEMORY %d/%d · USER %d/%d", sLen, sLim, mLen, mLim, uLen, uLim), mStatus, "")
	}

	if st != nil {
		factsCount := 0
		if facts, err := st.ListMemoryFacts(ctx, "", 100); err == nil {
			factsCount = len(facts)
		}
		dbMB := 0.0
		if info, err := os.Stat(filepath.Join(home, "state.db")); err == nil {
			dbMB = float64(info.Size()) / (1024 * 1024)
		}
		add("sqlite", "SQLite & Smart Memory", fmt.Sprintf("%.2f MB · %d episodic facts", dbMB, factsCount), "ok", "")
	}

	if dashAddr != "" {
		authState := "token ON"
		dStatus := "ok"
		if cfg == nil || strings.TrimSpace(cfg.Dashboard.Token) == "" {
			authState = "tanpa token"
			if !strings.HasPrefix(dashAddr, "127.0.0.1:") && !strings.HasPrefix(dashAddr, "localhost:") && !strings.HasPrefix(dashAddr, "[::1]:") {
				dStatus = "error"
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("Dashboard ter-bind ke `%s` tanpa `dashboard.token`! Set bearer token segera.", dashAddr))
			}
		}
		add("dashboard", "Web Dashboard", fmt.Sprintf("http://%s (%s)", dashAddr, authState), dStatus, "")
	} else {
		add("dashboard", "Web Dashboard", "nonaktif", "ok", "")
	}

	if logHub != nil {
		errs, wrns, total := logHub.Counts()
		lStatus := "ok"
		if errs > 0 {
			lStatus = "warn"
		}
		add("logs", "Log Buffer", fmt.Sprintf("%d entries (%d error, %d warn)", total, errs, wrns), lStatus, "")
	}
	return rep
}

func buildDoctorReport(
	ctx context.Context,
	cfg *config.Config,
	cr *agent.Runner,
	st *store.Store,
	mem *memory.Store,
	logHub *dashboard.LogHub,
	home, dashAddr string,
) string {
	rep := buildStructuredDoctor(ctx, cfg, cr, st, mem, logHub, home, dashAddr)
	var b strings.Builder
	fmt.Fprintf(&b, "🩺 **RENSTRA Doctor** (`%s`)\n\n", rep.Version)
	for _, c := range rep.Checks {
		icon := "✅"
		if c.Status == "warn" {
			icon = "⚠️"
		} else if c.Status == "error" {
			icon = "❌"
		}
		fmt.Fprintf(&b, "%s **%s:** `%s`\n", icon, c.Label, c.Value)
	}
	if len(rep.Warnings) == 0 {
		b.WriteString("\n✅ **Semua pemeriksaan sehat — tidak ada masalah kritis terdeteksi.**")
	} else {
		b.WriteString("\n⚠️ **Rekomendasi Perbaikan:**\n")
		for i, w := range rep.Warnings {
			fmt.Fprintf(&b, "%d. %s\n", i+1, w)
		}
		if rep.FixableCount > 0 {
			b.WriteString("\n💡 Jalankan `/doctor fix` (Telegram) atau `renstra doctor --fix` (CLI) untuk perbaikan otomatis aman.")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
