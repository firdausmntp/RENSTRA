package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RuntimeSettings represents safe tunable settings exposed in Web Dashboard / CLI.
type RuntimeSettings struct {
	MaxTurnTimeout   string  `json:"max_turn_timeout"`
	MaxIterations    int     `json:"max_iterations"`
	CompactThreshold float64 `json:"compact_threshold"`
	AutoCompact      bool    `json:"auto_compact"`
	AutoSyncUI       bool    `json:"auto_sync_ui"`
	GroupMode        string  `json:"group_mode"`
}

// ExtractRuntimeSettings builds a RuntimeSettings view from cfg.
func ExtractRuntimeSettings(cfg *Config) RuntimeSettings {
	if cfg == nil {
		cfg = defaults()
	}
	to := time.Duration(cfg.Agent.MaxTurnTimeout)
	if to <= 0 {
		to = 30 * time.Minute
	}
	mi := cfg.Agent.MaxIterations
	if mi <= 0 {
		mi = 80
	}
	gm := strings.TrimSpace(cfg.Telegram.GroupMode)
	if gm == "" {
		gm = "always"
	}
	return RuntimeSettings{
		MaxTurnTimeout:   to.String(),
		MaxIterations:    mi,
		CompactThreshold: cfg.Agent.Threshold(),
		AutoCompact:      cfg.Agent.AutoCompaction(),
		AutoSyncUI:       cfg.Dashboard.AutoSyncEnabled(),
		GroupMode:        gm,
	}
}

// UpdateRuntimeSettings validates and persists runtime settings into config.yaml.
func UpdateRuntimeSettings(in RuntimeSettings, cfg *Config) (*Config, error) {
	if cfg == nil {
		loaded, err := Load()
		if err != nil {
			return nil, err
		}
		cfg = loaded
	}
	if s := strings.TrimSpace(in.MaxTurnTimeout); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < time.Minute || d > 24*time.Hour {
			return cfg, fmt.Errorf("max_turn_timeout tidak valid (1m..24h): %q", s)
		}
		cfg.Agent.MaxTurnTimeout = Duration(d)
	}
	if in.MaxIterations > 0 {
		if in.MaxIterations < 5 || in.MaxIterations > 500 {
			return cfg, fmt.Errorf("max_iterations harus antara 5 dan 500")
		}
		cfg.Agent.MaxIterations = in.MaxIterations
	}
	if in.CompactThreshold > 0 {
		if in.CompactThreshold < 0.3 || in.CompactThreshold > 0.95 {
			return cfg, fmt.Errorf("compact_threshold harus antara 0.3 dan 0.95")
		}
		cfg.Agent.CompactThreshold = in.CompactThreshold
	}
	ac := in.AutoCompact
	cfg.Agent.AutoCompact = &ac
	as := in.AutoSyncUI
	cfg.Dashboard.AutoSyncUI = &as
	switch strings.ToLower(strings.TrimSpace(in.GroupMode)) {
	case "", "always":
		cfg.Telegram.GroupMode = "always"
	case "mention":
		cfg.Telegram.GroupMode = "mention"
	default:
		return cfg, fmt.Errorf("group_mode harus always atau mention")
	}
	if err := saveConfigStruct(cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// FixDoctorConfig upgrades risky legacy defaults (e.g. <=15m turn timeout or
// <60 iterations) in config.yaml after backing it up to config.yaml.bak.
func FixDoctorConfig(cfg *Config) (*Config, []string, error) {
	if cfg == nil {
		loaded, err := Load()
		if err != nil {
			return nil, nil, err
		}
		cfg = loaded
	}
	var changes []string
	if time.Duration(cfg.Agent.MaxTurnTimeout) <= 15*time.Minute {
		old := time.Duration(cfg.Agent.MaxTurnTimeout)
		cfg.Agent.MaxTurnTimeout = Duration(30 * time.Minute)
		changes = append(changes, fmt.Sprintf("max_turn_timeout: %s -> 30m0s", old))
	}
	if cfg.Agent.MaxIterations < 60 {
		old := cfg.Agent.MaxIterations
		cfg.Agent.MaxIterations = 80
		changes = append(changes, fmt.Sprintf("max_iterations: %d -> 80", old))
	}
	if cfg.Agent.AutoCompact == nil || !*cfg.Agent.AutoCompact {
		ac := true
		cfg.Agent.AutoCompact = &ac
		changes = append(changes, "auto_compact: enabled")
	}
	if len(changes) == 0 {
		return cfg, nil, nil
	}

	cfgPath := filepath.Join(Home(), "config.yaml")
	if raw, err := os.ReadFile(cfgPath); err == nil && len(raw) > 0 {
		_ = os.WriteFile(cfgPath+".bak", raw, 0o600)
	}
	if err := saveConfigStruct(cfg); err != nil {
		return cfg, nil, err
	}
	return cfg, changes, nil
}
