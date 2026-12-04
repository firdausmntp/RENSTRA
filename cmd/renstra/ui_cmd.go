package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"renstra/internal/config"
	"renstra/internal/dashboard"
)

func uiCmd(args []string, out io.Writer) error {
	sub := "status"
	if len(args) > 0 {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	home := config.Home()
	repo := cfg.Dashboard.UIRepo
	branch := cfg.Dashboard.UIBranch

	switch sub {
	case "status", "check":
		st := dashboard.CheckUIStatus(context.Background(), home, nil, repo, branch, true)
		fmt.Fprintf(out, "UI aktif  : %s (%s)\n", st.UIVersion, st.UISource)
		if st.Error != "" {
			fmt.Fprintf(out, "Remote    : gagal memeriksa (%s)\n", st.Error)
			return nil
		}
		fmt.Fprintf(out, "Remote UI : %s (branch: %s, compatible: %v)\n", st.RemoteVersion, st.RemoteBranch, st.Compatible)
		if st.UpdateAvailable {
			fmt.Fprintln(out, "💡 Update UI tersedia! Jalankan `renstra ui sync` (tanpa perlu update/release binary).")
		} else {
			fmt.Fprintln(out, "✅ UI sudah versi terbaru.")
		}
		return nil
	case "sync", "update":
		m, err := dashboard.SyncUI(context.Background(), home, repo, branch)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "✨ Web UI berhasil di-sync ke v%s (%s/dashboard-cache)\n", m.UIVersion, home)
		return nil
	case "reset":
		if err := dashboard.ResetSyncedUI(home); err != nil {
			return err
		}
		fmt.Fprintln(out, "↩️ Cache sync UI dihapus; kembali ke UI embedded bawaan binary.")
		return nil
	default:
		return fmt.Errorf("pemakaian: renstra ui <status|sync|reset>")
	}
}

func startUIAutoSyncLoop(ctx context.Context, cfg *config.Config, home string, srv *dashboard.Server, logger *slog.Logger) {
	if cfg == nil || !cfg.Dashboard.AutoSyncEnabled() || srv == nil {
		return
	}
	repo := cfg.Dashboard.UIRepo
	branch := cfg.Dashboard.UIBranch

	go func() {
		runCheck := func() {
			sctx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			st := dashboard.CheckUIStatus(sctx, home, nil, repo, branch, true)
			if !st.UpdateAvailable || !st.Compatible {
				return
			}
			m, err := dashboard.SyncUI(sctx, home, repo, branch)
			if err != nil {
				if logger != nil {
					logger.Warn("ui_auto_sync_failed", "error", err.Error())
				}
				return
			}
			srv.ReloadUIFS()
			if logger != nil {
				logger.Info("ui_auto_synced", "ui_version", m.UIVersion, "branch", st.RemoteBranch)
			}
		}

		// Slight delay so serve startup stays instant.
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
			runCheck()
		}
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				runCheck()
			}
		}
	}()
}
