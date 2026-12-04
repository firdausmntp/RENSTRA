package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExtractAndUpdateRuntimeSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("RENSTRA_HOME", home)

	cfg := defaults()
	if err := saveConfigStruct(cfg); err != nil {
		t.Fatalf("save initial config: %v", err)
	}

	got := ExtractRuntimeSettings(cfg)
	if got.MaxIterations <= 0 || got.MaxTurnTimeout == "" {
		t.Fatalf("unexpected defaults: %+v", got)
	}

	in := RuntimeSettings{
		MaxTurnTimeout:   "45m",
		MaxIterations:    120,
		CompactThreshold: 0.80,
		AutoCompact:      false,
		AutoSyncUI:       false,
		GroupMode:        "mention",
	}
	updated, err := UpdateRuntimeSettings(in, cfg)
	if err != nil {
		t.Fatalf("UpdateRuntimeSettings error: %v", err)
	}
	if time.Duration(updated.Agent.MaxTurnTimeout) != 45*time.Minute {
		t.Fatalf("expected 45m timeout, got %v", updated.Agent.MaxTurnTimeout)
	}
	if updated.Agent.MaxIterations != 120 || updated.Telegram.GroupMode != "mention" {
		t.Fatalf("unexpected updated fields: %+v %+v", updated.Agent, updated.Telegram)
	}
	if updated.Dashboard.AutoSyncEnabled() {
		t.Fatalf("expected AutoSyncEnabled false after disabling")
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if time.Duration(reloaded.Agent.MaxTurnTimeout) != 45*time.Minute || reloaded.Agent.MaxIterations != 120 {
		t.Fatalf("persisted mismatch: %+v", reloaded.Agent)
	}

	if _, err := UpdateRuntimeSettings(RuntimeSettings{MaxIterations: 2}, reloaded); err == nil {
		t.Fatalf("expected error for max_iterations=2")
	}
	if _, err := UpdateRuntimeSettings(RuntimeSettings{GroupMode: "invalid"}, reloaded); err == nil {
		t.Fatalf("expected error for invalid group_mode")
	}
}

func TestFixDoctorConfigCreatesBackupAndUpgradesLegacy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("RENSTRA_HOME", home)

	ac := false
	cfg := defaults()
	cfg.Agent.MaxTurnTimeout = Duration(10 * time.Minute)
	cfg.Agent.MaxIterations = 30
	cfg.Agent.AutoCompact = &ac
	if err := saveConfigStruct(cfg); err != nil {
		t.Fatalf("seed config: %v", err)
	}

	fixed, changes, err := FixDoctorConfig(cfg)
	if err != nil {
		t.Fatalf("FixDoctorConfig error: %v", err)
	}
	if len(changes) != 3 {
		t.Fatalf("expected 3 changes, got %v", changes)
	}
	if time.Duration(fixed.Agent.MaxTurnTimeout) != 30*time.Minute || fixed.Agent.MaxIterations != 80 || !fixed.Agent.AutoCompaction() {
		t.Fatalf("unexpected fixed values: %+v", fixed.Agent)
	}
	if _, err := os.Stat(filepath.Join(home, "config.yaml.bak")); err != nil {
		t.Fatalf("expected config.yaml.bak to be written: %v", err)
	}

	// Second call should be a no-op
	_, secondChanges, err := FixDoctorConfig(fixed)
	if err != nil || len(secondChanges) != 0 {
		t.Fatalf("expected no changes on second pass, got changes=%v err=%v", secondChanges, err)
	}
}
