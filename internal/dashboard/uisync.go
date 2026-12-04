package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// CurrentAPIVersion is the backend REST/SSE contract version supported by this binary.
const CurrentAPIVersion = 1

const (
	defaultUIRepo   = "firdausmntp/RENSTRA"
	defaultUIBranch = "main"
)

// UIManifest describes a remotely syncable dashboard UI bundle.
type UIManifest struct {
	UIVersion     string   `json:"ui_version"`
	MinAPIVersion int      `json:"min_api_version"`
	MaxAPIVersion int      `json:"max_api_version"`
	Files         []string `json:"files"`
}

// UIStatus reports active local/synced/embedded UI state and optional remote update check.
type UIStatus struct {
	UISource        string `json:"ui_source"`
	UIVersion       string `json:"ui_version"`
	RemoteVersion   string `json:"remote_version,omitempty"`
	RemoteBranch    string `json:"remote_branch,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
	Compatible      bool   `json:"compatible"`
	Error           string `json:"error,omitempty"`
}

// CompareUIVersion compares two semver strings (e.g. "1.5.0" vs "1.4.6").
// Returns 1 if a > b, -1 if a < b, 0 if equal.
func CompareUIVersion(a, b string) int {
	pa := parseUISemver(a)
	pb := parseUISemver(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func parseUISemver(v string) [3]int {
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	var out [3]int
	parts := strings.Split(v, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}

func isManifestCompatible(m UIManifest) bool {
	if m.MinAPIVersion > CurrentAPIVersion {
		return false
	}
	if m.MaxAPIVersion > 0 && CurrentAPIVersion > m.MaxAPIVersion {
		return false
	}
	return true
}

// ResolveUIFS selects the active UI filesystem using 3-layer priority:
// 1. $RENSTRA_HOME/dashboard-ui/ (local override)
// 2. $RENSTRA_HOME/dashboard-cache/ (synced from GitHub)
// 3. Embedded UI inside the Go binary (fallback)
func ResolveUIFS(homeDir string, embedded fs.FS) (fs.FS, string, string) {
	if strings.TrimSpace(homeDir) != "" {
		localDir := filepath.Join(homeDir, "dashboard-ui")
		if hasIndex(localDir) {
			return os.DirFS(localDir), "local", readManifestVersion(localDir)
		}
		cacheDir := filepath.Join(homeDir, "dashboard-cache")
		if hasIndex(cacheDir) {
			return os.DirFS(cacheDir), "synced", readManifestVersion(cacheDir)
		}
	}
	return embedded, "embedded", embeddedManifestVersion(embedded)
}

func embeddedManifestVersion(embedded fs.FS) string {
	if embedded == nil {
		return ""
	}
	raw, err := fs.ReadFile(embedded, "manifest.json")
	if err != nil {
		return ""
	}
	var m UIManifest
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	return m.UIVersion
}

func hasIndex(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "index.html"))
	return err == nil && !st.IsDir()
}

func readManifestVersion(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return ""
	}
	var m UIManifest
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	return m.UIVersion
}

func uiCandidateBranches(branch string) []string {
	br := strings.TrimSpace(branch)
	if br != "" {
		return []string{br}
	}
	return []string{defaultUIBranch, "feat/core-agent"}
}

func fetchBestRemoteManifest(ctx context.Context, client *http.Client, repo, branch string) (baseURL, pickedBranch string, manifest UIManifest, raw []byte, err error) {
	if strings.TrimSpace(repo) == "" {
		repo = defaultUIRepo
	}
	repo = strings.Trim(repo, "/")
	branches := uiCandidateBranches(branch)

	var bestIncompatErr error
	var lastErr error
	foundCompat := false

	for _, br := range branches {
		candBase := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/internal/dashboard/ui", repo, strings.Trim(br, "/"))
		data, ferr := fetchUIFile(ctx, client, candBase+"/manifest.json")
		if ferr != nil {
			lastErr = ferr
			continue
		}
		var m UIManifest
		if uerr := json.Unmarshal(data, &m); uerr != nil {
			lastErr = fmt.Errorf("manifest UI tidak valid di branch %s: %w", br, uerr)
			continue
		}
		if !isManifestCompatible(m) {
			bestIncompatErr = fmt.Errorf("UI %s butuh API versi %d..%d (binary saat ini API v%d); jalankan renstra update",
				m.UIVersion, m.MinAPIVersion, m.MaxAPIVersion, CurrentAPIVersion)
			continue
		}
		if !foundCompat || CompareUIVersion(m.UIVersion, manifest.UIVersion) > 0 {
			foundCompat = true
			baseURL = candBase
			pickedBranch = br
			manifest = m
			raw = data
		}
	}
	if foundCompat {
		return baseURL, pickedBranch, manifest, raw, nil
	}
	if bestIncompatErr != nil {
		return "", "", UIManifest{}, nil, bestIncompatErr
	}
	if lastErr != nil {
		return "", "", UIManifest{}, nil, fmt.Errorf("gagal mengambil manifest UI: %w", lastErr)
	}
	return "", "", UIManifest{}, nil, errors.New("manifest UI tidak ditemukan")
}

// CheckUIStatus inspects local/embedded UI version and optionally queries GitHub for updates.
func CheckUIStatus(ctx context.Context, homeDir string, embedded fs.FS, repo, branch string, checkRemote bool) UIStatus {
	_, src, ver := ResolveUIFS(homeDir, embedded)
	st := UIStatus{UISource: src, UIVersion: ver, Compatible: true}
	if !checkRemote {
		return st
	}
	client := &http.Client{Timeout: 10 * time.Second}
	_, pickedBranch, m, _, err := fetchBestRemoteManifest(ctx, client, repo, branch)
	if err != nil {
		st.Error = err.Error()
		if strings.Contains(err.Error(), "butuh API versi") {
			st.Compatible = false
		}
		return st
	}
	st.RemoteVersion = m.UIVersion
	st.RemoteBranch = pickedBranch
	st.UpdateAvailable = m.UIVersion != "" && CompareUIVersion(m.UIVersion, ver) > 0
	return st
}

// SyncUI downloads the newest compatible dashboard UI bundle from GitHub into
// $RENSTRA_HOME/dashboard-cache/ atomically without rebuilding the Go binary.
func SyncUI(ctx context.Context, homeDir, repo, branch string) (*UIManifest, error) {
	if strings.TrimSpace(homeDir) == "" {
		return nil, errors.New("home directory kosong")
	}
	client := &http.Client{Timeout: 20 * time.Second}
	baseURL, _, manifest, rawManifest, err := fetchBestRemoteManifest(ctx, client, repo, branch)
	if err != nil {
		return nil, err
	}
	if len(manifest.Files) == 0 {
		return nil, errors.New("daftar file pada manifest UI kosong")
	}

	tmpDir := filepath.Join(homeDir, "dashboard-cache.tmp")
	_ = os.RemoveAll(tmpDir)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	if err := os.WriteFile(filepath.Join(tmpDir, "manifest.json"), rawManifest, 0o644); err != nil {
		return nil, err
	}

	for _, rel := range manifest.Files {
		clean := filepath.ToSlash(filepath.Clean(strings.TrimLeft(rel, "/")))
		if clean == "." || strings.HasPrefix(clean, "..") || !isAllowedUIExt(clean) {
			return nil, fmt.Errorf("path UI tidak diizinkan: %q", rel)
		}
		if clean == "manifest.json" {
			continue
		}
		data, err := fetchUIFile(ctx, client, baseURL+"/"+clean)
		if err != nil {
			return nil, fmt.Errorf("gagal mengunduh %s: %w", clean, err)
		}
		dst := filepath.Join(tmpDir, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return nil, err
		}
	}

	if !hasIndex(tmpDir) {
		return nil, errors.New("index.html tidak ditemukan pada bundle UI")
	}

	cacheDir := filepath.Join(homeDir, "dashboard-cache")
	backupDir := filepath.Join(homeDir, "dashboard-cache.bak")
	_ = os.RemoveAll(backupDir)
	if _, err := os.Stat(cacheDir); err == nil {
		if err := os.Rename(cacheDir, backupDir); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(tmpDir, cacheDir); err != nil {
		if _, berr := os.Stat(backupDir); berr == nil {
			_ = os.Rename(backupDir, cacheDir)
		}
		return nil, err
	}
	_ = os.RemoveAll(backupDir)
	return &manifest, nil
}

// ResetSyncedUI removes the remote-synced cache and reverts to the built-in embedded UI.
func ResetSyncedUI(homeDir string) error {
	if strings.TrimSpace(homeDir) == "" {
		return nil
	}
	return os.RemoveAll(filepath.Join(homeDir, "dashboard-cache"))
}

func fetchUIFile(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func isAllowedUIExt(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range []string{".html", ".css", ".js", ".svg", ".json", ".png"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}
