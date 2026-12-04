package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"renstra/internal/agent"
	"renstra/internal/config"
	"renstra/internal/cron"
	"renstra/internal/dashboard"
	"renstra/internal/mcp"
	"renstra/internal/memory"
	"renstra/internal/skill"
	"renstra/internal/store"
	"renstra/internal/telegram"
	"renstra/internal/tool"
	"renstra/internal/update"
)

// serveCmd runs the Telegram gateway + cron runner + web dashboard concurrently.
func serveCmd(args []string) error {
	sflags, err := parseServeFlags(args)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	if ms, err := strconv.Atoi(os.Getenv("RENSTRA_RESTART_DELAY_MS")); err == nil && ms > 0 && ms <= 5000 {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	home := config.Home()
	cfgPath := filepath.Join(home, "config.yaml")

	logHub := dashboard.NewLogHub(filepath.Join(home, "logs"), 1000, os.Stderr)
	logger := slog.New(logHub)

	token := cfg.Telegram.Token
	allowedUsers := append([]int64(nil), cfg.Telegram.AllowedUsers...)
	allowedUsers = append(allowedUsers, cfg.Telegram.AllowedChats...)

	if token == "" {
		return fmt.Errorf("telegram.token belum diset di %s; jalankan `renstra setup`", cfgPath)
	}
	if len(allowedUsers) == 0 {
		logger.Warn("telegram_allowed_users_empty", "hint", "bot akan menolak semua pesan masuk hingga telegram.allowed_users diisi")
	}

	st, err := store.Open(filepath.Join(home, "state.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pollTimeout := time.Duration(cfg.Telegram.PollTimeout)
	if pollTimeout == 0 {
		pollTimeout = 30 * time.Second
	}

	workspace := filepath.Join(home, "workspace")
	_ = os.MkdirAll(filepath.Join(workspace, "tmp"), 0o755)
	pruneRetention(cfg, home, workspace)

	_ = st.PruneUpdatesSeen(ctx)
	recentIDs, _ := st.RecentUpdateIDs(ctx, 500)
	var handler *telegramHandler
	errLog := newErrorLogRecorder(home, version)
	bot, err := telegram.New(telegram.Config{
		Token:         token,
		AllowedUsers:  allowedUsers,
		AllowedTopics: cfg.Telegram.AllowedTopics,
		GroupMode:     cfg.Telegram.GroupMode,
		PollTimeout:   pollTimeout,
		WorkspaceDir:  workspace,
		OnSeen: func(id int64) {
			sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer scancel()
			_ = st.MarkUpdateSeen(sctx, id)
		},
		OnAutoApprove: func(cid int64) {
			if handler != nil {
				sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer scancel()
				_ = handler.setApprovalMode(sctx, cid, "auto")
			}
		},
		OnCallback: func(cctx context.Context, cid, mid int64, data string) {
			if handler != nil {
				handler.HandleCallback(cctx, cid, mid, data)
			}
		},
		OnErrorLog: func(ectx context.Context, cid int64, e error) string {
			modelName := ""
			if handler != nil {
				modelName = handler.runnerForChat(ectx, cid).GetModel()
			}
			logger.Error("telegram_runtime_error", "chat_id", cid, "model", modelName, "error", e.Error())
			return errLog.recordAndWriteSnapshot(cid, modelName, e)
		},
		OnTopicsChanged: func(cid int64, topics map[int64]string) {
			sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer scancel()
			_ = st.SaveChatTopics(sctx, cid, topics)
		},
		Transcribe: buildTranscriber(cfg),
	})
	if err != nil {
		return err
	}
	if savedTopics, err := st.LoadAllChatTopics(ctx); err == nil {
		bot.SeedTopics(savedTopics)
	}
	bot.SeedHarvestedTopics(st.HarvestTopicsFromHistory(ctx))
	for _, id := range recentIDs {
		bot.MarkSeen(id)
	}

	pcfg, model, err := config.Resolve(cfg.DefaultModel, cfg)
	if err != nil {
		return err
	}
	prov, err := buildProvider(pcfg)
	if err != nil {
		return err
	}

	memStore, err := memory.Open(filepath.Join(home, "memory"))
	if err != nil {
		return err
	}
	skillReg, err := skill.Load(
		skill.Layer{Dir: filepath.Join(workspace, ".skills"), Writable: false},
		skill.Layer{Dir: filepath.Join(workspace, "skills"), Writable: false},
		skill.Layer{Dir: filepath.Join(home, "skills"), Writable: true},
		skill.Layer{Dir: filepath.Join(globalBaseDir(), "skills"), Writable: false},
	)
	if err != nil {
		return err
	}

	mc := pcfg.ModelConfig(model)
	auxProv, auxModel, auxIn, auxOut, auxErr := resolveAuxTarget(cfg, prov, model, mc)
	if auxErr != nil {
		logger.Warn("aux_model_invalid", "aux_model", cfg.Agent.AuxModel, "error", auxErr.Error())
	}

	runner := &agent.Runner{
		Provider:           prov,
		Tools:              tool.NewRegistry(),
		Store:              st,
		Model:              model,
		AuxModel:           auxModel,
		AuxProvider:        auxProv,
		AuxPriceIn:         auxIn,
		AuxPriceOut:        auxOut,
		Cwd:                workspace,
		MaxIters:           cfg.Agent.MaxIterations,
		MaxTokens:          mc.MaxOutput,
		PriceIn:            mc.PriceIn,
		PriceOut:           mc.PriceOut,
		ContextWindow:      mc.Context,
		AutoCompact:        cfg.Agent.AutoCompaction(),
		DisableAutoCompact: !cfg.Agent.AutoCompaction(),
		Threshold:          cfg.Agent.Threshold(),
		Vision:             mc.Vision,
		ToolsDisabled:      mc.Tools != nil && !*mc.Tools,
		TurnTimeout:        time.Duration(cfg.Agent.MaxTurnTimeout),
		Limits:             cfg.Limits,
		PromptPrefix:       cfg.Agent.SystemPromptPrefix,
		ApprovalCfg:        cfg.Approval,
		Fallbacks:          buildFallbacks(cfg),
		Memory:             memStore,
		Skills:             skillReg,
		Logger:             logger,
	}

	checkpointsDir := filepath.Join(home, "checkpoints")
	wfTool := tool.NewWriteFile(workspace)
	wfTool.BackupDir = checkpointsDir
	patchTool := tool.NewPatch(workspace)
	patchTool.BackupDir = checkpointsDir
	webFetchTool := tool.NewWebFetch()
	webFetchTool.AllowPrivate = cfg.Tools.AllowPrivateFetch

	memTool := tool.NewMemory(memStore)
	memTool.SetFactStore(st)
	jobMgr := tool.NewJobManager(workspace, func(cid int64, info tool.BgJobInfo, tail string) {
		icon := "✅"
		if info.Status != "done" {
			icon = "⚠️"
		}
		msg := fmt.Sprintf("%s **Background Job Selesai** (`%s`)\n• **Status:** `%s` (exit `%d`, `%ds`)\n• **Cmd:** `%s`", icon, info.ID, info.Status, info.ExitCode, info.ElapsedSec, info.Cmd)
		if tail != "" {
			if len([]rune(tail)) > 1500 {
				r := []rune(tail)
				tail = string(r[len(r)-1500:])
			}
			msg += "\n```\n" + tail + "\n```"
		}
		nctx, ncancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ncancel()
		_ = bot.SendMessage(nctx, cid, msg)
	})
	candidates := []tool.Tool{
		tool.NewTerminal(workspace, 0),
		tool.NewJob(jobMgr),
		tool.NewReadFile(workspace),
		wfTool,
		patchTool,
		webFetchTool,
		tool.NewWebSearch(),
		memTool,
		tool.NewSkill(skillReg),
		tool.NewCron(st, 0),
		tool.NewDelegate(runner, 0),
		tool.NewSessionSearch(st),
		tool.NewSendFile(workspace, bot),
		tool.NewSendTelegram(bot),
		tool.NewTelegramManage(bot),
	}
	for _, t := range candidates {
		if cfg.Tools.IsEnabled(t.Name()) {
			runner.Tools.Add(t)
		}
	}

	mcpCtx, mcpCancel := context.WithTimeout(ctx, 15*time.Second)
	mcpServers, mcpErrors := mcp.ConnectAll(mcpCtx, loadMCPConfigs())
	mcpCancel()
	for _, s := range mcpServers {
		defer s.Client.Close()
		for _, t := range s.Tools {
			runner.Tools.Add(t)
		}
	}
	for _, merr := range mcpErrors {
		fmt.Fprintf(os.Stderr, "peringatan MCP: %v\n", merr)
	}

	approvalWait := time.Duration(cfg.Approval.Timeout)
	if approvalWait == 0 {
		approvalWait = 120 * time.Second
	}

	handler = &telegramHandler{
		bot:             bot,
		runner:          runner,
		store:           st,
		cfg:             cfg,
		errLog:          errLog,
		approvalTimeout: approvalWait,
		jobMgr:          jobMgr,
	}
	runner.Approve = func(actx context.Context, name string, args json.RawMessage) (bool, error) {
		cid := tool.ChatIDFrom(actx)
		if cid == 0 {
			return false, nil
		}
		return handler.Approve(actx, cid, name, string(args))
	}

	if interruptedChats, err := st.RecoverInterruptedTurns(ctx); err == nil {
		for _, cid := range interruptedChats {
			_ = bot.SendMessage(ctx, cid, "ℹ️ Bot baru saja dimulai ulang. Proses yang sedang berjalan sebelumnya terhenti.")
		}
	}
	if err := bot.SetMyCommands(ctx, telegram.DefaultCommands()); err != nil {
		logger.Warn("telegram_set_my_commands_failed", "error", err.Error())
	}
	if info, err := bot.GetMe(ctx); err == nil && info != nil {
		logger.Info("telegram_bot_ready", "username", info.Username, "can_join_groups", info.CanJoinGroups, "has_topic_sidebar", info.HasTopicSidebar)
	}
	if err := bot.SetMySettings(ctx, telegram.BotSettings{
		CanJoinGroups:           cfg.Telegram.CanJoinGroups,
		CanReadAllGroupMessages: cfg.Telegram.CanReadAllGroupMessages,
		HasTopicsEnabled:        cfg.Telegram.HasTopicsEnabled,
		HasTopicSidebar:         cfg.Telegram.HasTopicSidebar,
		CallbackQueryMode:       cfg.Telegram.CallbackQueryMode,
	}); err != nil {
		logger.Warn("telegram_set_my_settings_failed", "error", err.Error())
	}

	if rel, isNewer := update.PeekCachedUpdate(home, version); isNewer && rel != nil {
		handler.SetLatestVersion(rel.TagName)
	}
	go func() {
		check := func() {
			if rel, isNewer := update.CheckCachedUpdate(home, version, 6*time.Hour); isNewer && rel != nil {
				handler.SetLatestVersion(rel.TagName)
				logger.Info("renstra_update_available", "current", version, "latest", rel.TagName, "url", rel.HTMLURL)
			}
		}
		check()
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				check()
			}
		}
	}()

	cronRunner := runner.Clone()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				fmt.Fprintf(os.Stderr, "panic di cron: %v\n", r)
			}
		}()
		_ = cron.Run(ctx, st, time.Local, func(cctx context.Context, job cron.Job) {
			defer func() {
				if r := recover(); r != nil {
					_ = bot.SendMessage(cctx, job.ChatID, fmt.Sprintf("[cron %d panic]: %v", job.ID, r))
				}
			}()
			ans, err := cronRunner.Run(agent.WithUnattended(cctx), job.ChatID, job.Prompt)
			if err != nil {
				_ = bot.SendMessage(cctx, job.ChatID, fmt.Sprintf("[cron %d error]: %v", job.ID, err))
				return
			}
			_ = bot.SendMessage(cctx, job.ChatID, ans)
		}, 30*time.Second)
	}()

	if cleanupPID, err := writePIDFile(home); err == nil {
		defer cleanupPID()
	}

	mcpToolCount := 0
	for _, s := range mcpServers {
		mcpToolCount += len(s.Tools)
	}
	dashAddr, dashSrv := startDashboardServer(ctx, cfg, sflags, home, st, memStore, skillReg, runner, handler, logHub, logger)
	handler.dashSrv = dashSrv
	if dashAddr != "" {
		handler.dashAddr = dashAddr
		handler.logHub = logHub
		fmt.Printf("renstra gateway berjalan (model: %s | dashboard: http://%s). Tekan Ctrl+C untuk berhenti.\n", model, dashAddr)
	} else {
		fmt.Printf("renstra gateway berjalan (model: %s). Tekan Ctrl+C untuk berhenti.\n", model)
	}
	if time.Duration(cfg.Agent.MaxTurnTimeout) <= 15*time.Minute || cfg.Agent.MaxIterations < 60 {
		logger.Warn("config_long_horizon_low",
			"max_turn_timeout", time.Duration(cfg.Agent.MaxTurnTimeout).String(),
			"max_iterations", cfg.Agent.MaxIterations,
			"hint", "jalankan `renstra doctor --fix` atau `/doctor fix` agar tugas panjang tidak mudah timeout",
		)
	}
	notifyRestartReady(ctx, bot, st, cfg, home, model, pcfg.Kind, mc.Context, len(mcpServers), mcpToolCount, len(skillReg.Names()), dashAddr)
	go func() {
		<-ctx.Done()
		if _, err := os.Stat(filepath.Join(home, restartNotifyFile)); os.IsNotExist(err) {
			writeRestartNotify(home, 0, "System / signal restart")
		}
	}()
	return bot.Run(ctx, handler)
}
