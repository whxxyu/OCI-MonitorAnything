package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"oci-monitor-anything/internal/alert"
	"oci-monitor-anything/internal/auth"
	"oci-monitor-anything/internal/prober"
	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/telegram"
	"oci-monitor-anything/internal/webpush"
)

const (
	githubReleasesPageURL = "https://github.com/whxxyu/OCI-MonitorAnything/releases"
	updateCheckTTL        = 12 * time.Hour
)

// githubRepoAPIBase is a package var so unit tests can inject a local httptest server.
var githubRepoAPIBase = "https://api.github.com/repos/whxxyu/OCI-MonitorAnything"

type updateInfo struct {
	LatestVersion   string
	LatestCommit    string
	UpdateAvailable bool
	UpdateKind      string // "version" | "patch"
	PatchCommits    int
	ReleaseURL      string
	CheckedAt       time.Time
}

func (h *Hub) runtimeAppName() string {
	h.cfgMu.RLock()
	name := h.cfg.AppName
	h.cfgMu.RUnlock()
	if strings.TrimSpace(name) == "" {
		return "OCI-MonitorAnything"
	}
	return name
}

func (h *Hub) runtimeTimezone() string {
	h.cfgMu.RLock()
	tz := h.cfg.Timezone
	h.cfgMu.RUnlock()
	if strings.TrimSpace(tz) == "" {
		return "UTC"
	}
	return tz
}

func resolveTimezone(tzName string) (string, *time.Location, error) {
	tzName = strings.TrimSpace(tzName)
	if tzName == "" {
		return "UTC", time.UTC, nil
	}
	if strings.EqualFold(tzName, "WIB") {
		tzName = "Asia/Jakarta"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		if strings.EqualFold(tzName, "Asia/Jakarta") {
			return "Asia/Jakarta", time.FixedZone("WIB", 7*3600), nil
		}
		return "", nil, fmt.Errorf("invalid IANA timezone %q", tzName)
	}
	return tzName, loc, nil
}

// compareSemver compares major.minor.patch versions (ignoring leading 'v' and pre-release suffixes).
// Returns +1 if a > b, -1 if a < b, 0 if equal, and ok=false when either string is not valid semver.
func compareSemver(a, b string) (int, bool) {
	parse := func(v string) ([3]int, bool) {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		if len(parts) < 2 || len(parts) > 3 {
			return [3]int{}, false
		}
		var out [3]int
		for i, p := range parts {
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 {
				return [3]int{}, false
			}
			out[i] = n
		}
		return out, true
	}
	av, okA := parse(a)
	bv, okB := parse(b)
	if !okA || !okB {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if av[i] > bv[i] {
			return 1, true
		}
		if av[i] < bv[i] {
			return -1, true
		}
	}
	return 0, true
}

// isNewerSemver reports whether latest is strictly newer than current.
func isNewerSemver(latest, current string) bool {
	cmp, ok := compareSemver(latest, current)
	return ok && cmp > 0
}

func isValidCommitHex(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func shortCommitSHA(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !isValidCommitHex(s) {
		return ""
	}
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func parseCompareStatus(r io.Reader) (status string, aheadBy int, ok bool) {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return "", 0, false
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim || delim != '{' {
		return "", 0, false
	}
	var hasStatus, hasAhead bool
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			break
		}
		key, _ := keyTok.(string)
		switch key {
		case "status":
			if err := dec.Decode(&status); err == nil {
				hasStatus = true
			}
		case "ahead_by":
			if err := dec.Decode(&aheadBy); err == nil {
				hasAhead = true
			}
		default:
			var discard json.RawMessage
			if err := dec.Decode(&discard); err != nil {
				return status, aheadBy, hasStatus && hasAhead
			}
		}
		if hasStatus && hasAhead {
			return status, aheadBy, true
		}
	}
	return status, aheadBy, hasStatus && hasAhead
}

func fetchTagCommitSHA(ctx context.Context, client *http.Client, tagName string) string {
	u := strings.TrimRight(githubRepoAPIBase, "/") + "/commits/" + url.PathEscape(tagName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github.sha")
	req.Header.Set("User-Agent", "OCI-MonitorAnything/"+hubVersion())
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return ""
	}
	return shortCommitSHA(string(raw))
}

func fetchCompareAhead(ctx context.Context, client *http.Client, baseCommit, tagName string) (status string, aheadBy int, ok bool) {
	u := strings.TrimRight(githubRepoAPIBase, "/") + "/compare/" + url.PathEscape(baseCommit) + "..." + url.PathEscape(tagName) + "?per_page=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", 0, false
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OCI-MonitorAnything/"+hubVersion())
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, false
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", 0, false
	}
	return parseCompareStatus(io.LimitReader(resp.Body, 4<<20))
}

func (h *Hub) updateCheckDisabled() bool {
	if h.cfg.DemoMode {
		return true
	}
	v := strings.ToLower(strings.TrimSpace(os.Getenv("NO_UPDATE_CHECK")))
	return v == "1" || v == "true" || v == "yes"
}

func (h *Hub) cachedUpdateInfo() updateInfo {
	h.updateMu.RLock()
	info := h.updateInfo
	h.updateMu.RUnlock()
	return info
}

func (h *Hub) refreshUpdateInfo(ctx context.Context, force bool) updateInfo {
	if h.updateCheckDisabled() {
		return updateInfo{}
	}
	h.updateMu.RLock()
	cur := h.updateInfo
	h.updateMu.RUnlock()
	if !force && !cur.CheckedAt.IsZero() && time.Since(cur.CheckedAt) < updateCheckTTL {
		return cur
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 6 * time.Second}

	latestURL := strings.TrimRight(githubRepoAPIBase, "/") + "/releases/latest"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, latestURL, nil)
	if err != nil {
		return cur
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OCI-MonitorAnything/"+hubVersion())

	resp, err := client.Do(req)
	if err != nil {
		return cur
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8192))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return cur
	}
	var gh struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32768)).Decode(&gh); err != nil {
		return cur
	}
	rawTag := strings.TrimSpace(gh.TagName)
	latest := strings.TrimPrefix(rawTag, "v")
	if latest == "" {
		return cur
	}
	relURL := strings.TrimSpace(gh.HTMLURL)
	if relURL == "" {
		relURL = githubReleasesPageURL
	}

	next := updateInfo{
		LatestVersion: latest,
		ReleaseURL:    relURL,
		CheckedAt:     time.Now(),
	}

	cmp, okCmp := compareSemver(latest, hubVersion())
	if okCmp && cmp > 0 {
		next.UpdateAvailable = true
		next.UpdateKind = "version"
	} else if okCmp && cmp == 0 {
		curCommit := shortCommitSHA(hubCommit())
		if curCommit != "" {
			if tagSHA := fetchTagCommitSHA(reqCtx, client, rawTag); tagSHA != "" {
				next.LatestCommit = tagSHA
				if !strings.EqualFold(tagSHA, curCommit) {
					if status, aheadBy, ok := fetchCompareAhead(reqCtx, client, curCommit, rawTag); ok && status == "ahead" && aheadBy > 0 {
						next.UpdateAvailable = true
						next.UpdateKind = "patch"
						next.PatchCommits = aheadBy
					}
				}
			}
		}
	}

	h.updateMu.Lock()
	h.updateInfo = next
	h.updateMu.Unlock()
	return next
}

func (h *Hub) handleSettingsFull(w http.ResponseWriter, r *http.Request, user string) {
	switch r.Method {
	case http.MethodGet:
		hr, en := h.tgBot.Schedule()
		th := h.alerts.Thresholds()
		subCount := 0
		if !h.cfg.DemoMode {
			subCount = h.store.CountPushSubscriptions()
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"app_name":              h.runtimeAppName(),
			"default_lang":          telegram.GetConfig().Lang,
			"timezone":              h.runtimeTimezone(),
			"daily_digest_hour":     hr,
			"daily_digest_enabled":  en,
			"alert_ram_warn":        th.RAMWarn,
			"alert_ram_crit":        th.RAMCrit,
			"alert_disk_warn":       th.DiskWarn,
			"alert_disk_crit":       th.DiskCrit,
			"alert_ssl_days":        th.SSLDays,
			"alert_ssh_login":       h.alerts.SSHAlertEnabled(),
			"has_password_override": h.auth.HasPasswordOverride(),
			"two_fa_enabled":        h.is2FAEnabled(),
			"telegram_configured":   h.alerts.TelegramConfigured(),
			"telegram_enabled":      h.alerts.TelegramEnabled(),
			"push_supported":        h.webpush != nil || h.cfg.DemoMode,
			"push_subscriptions":    subCount,
			"demo_mode":             h.cfg.DemoMode,
		})

	case http.MethodPost:
		var body struct {
			AppName            *string  `json:"app_name"`
			Lang               *string  `json:"lang"`
			Timezone           *string  `json:"timezone"`
			DailyDigestHour    *int     `json:"daily_digest_hour"`
			DailyDigestEnabled *bool    `json:"daily_digest_enabled"`
			AlertRAMWarn       *float64 `json:"alert_ram_warn"`
			AlertRAMCrit       *float64 `json:"alert_ram_crit"`
			AlertDiskWarn      *float64 `json:"alert_disk_warn"`
			AlertDiskCrit      *float64 `json:"alert_disk_crit"`
			AlertSSLDays       *int     `json:"alert_ssl_days"`
			AlertSSHLogin      *bool    `json:"alert_ssh_login"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
			return
		}

		hr, en := h.tgBot.Schedule()
		if body.DailyDigestHour != nil {
			if *body.DailyDigestHour < 0 || *body.DailyDigestHour > 23 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "hour must be 0..23"})
				return
			}
			hr = *body.DailyDigestHour
		}
		if body.DailyDigestEnabled != nil {
			en = *body.DailyDigestEnabled
		}

		appName := h.runtimeAppName()
		if body.AppName != nil {
			trimmed := strings.TrimSpace(*body.AppName)
			if len(trimmed) < 2 || len(trimmed) > 48 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("App name must be 2–48 characters", "Nama aplikasi harus 2–48 karakter")})
				return
			}
			appName = trimmed
		}

		tzName := h.runtimeTimezone()
		var tzLoc *time.Location
		if body.Timezone != nil && strings.TrimSpace(*body.Timezone) != "" {
			resolvedName, loc, err := resolveTimezone(*body.Timezone)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			tzName = resolvedName
			tzLoc = loc
		}

		th := h.alerts.Thresholds()
		thChanged := false
		if body.AlertRAMWarn != nil {
			th.RAMWarn = *body.AlertRAMWarn
			thChanged = true
		}
		if body.AlertRAMCrit != nil {
			th.RAMCrit = *body.AlertRAMCrit
			thChanged = true
		}
		if body.AlertDiskWarn != nil {
			th.DiskWarn = *body.AlertDiskWarn
			thChanged = true
		}
		if body.AlertDiskCrit != nil {
			th.DiskCrit = *body.AlertDiskCrit
			thChanged = true
		}
		if body.AlertSSLDays != nil {
			th.SSLDays = *body.AlertSSLDays
			thChanged = true
		}
		th = alert.NormalizeThresholds(th)

		if h.cfg.DemoMode {
			sshEn := h.alerts.SSHAlertEnabled()
			if body.AlertSSHLogin != nil {
				sshEn = *body.AlertSSHLogin
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"ok":                   true,
				"simulated":            true,
				"app_name":             h.runtimeAppName(),
				"default_lang":         telegram.GetConfig().Lang,
				"timezone":             h.runtimeTimezone(),
				"daily_digest_hour":    hr,
				"daily_digest_enabled": en,
				"alert_ram_warn":       th.RAMWarn,
				"alert_ram_crit":       th.RAMCrit,
				"alert_disk_warn":      th.DiskWarn,
				"alert_disk_crit":      th.DiskCrit,
				"alert_ssl_days":       th.SSLDays,
				"alert_ssh_login":      sshEn,
				"message":              telegram.L("Demo mode: settings update simulated (not persisted on public demo)", "Mode demo: perubahan pengaturan disimulasikan (tidak disimpan di demo publik)"),
			})
			return
		}

		if body.AppName != nil {
			_ = h.store.SetSetting("app_name", appName)
			h.cfgMu.Lock()
			h.cfg.AppName = appName
			h.cfgMu.Unlock()
			telegram.SetAppName(appName)
		}
		if tzLoc != nil {
			_ = h.store.SetSetting("timezone", tzName)
			h.cfgMu.Lock()
			h.cfg.Timezone = tzName
			h.cfg.Location = tzLoc
			h.cfgMu.Unlock()
			telegram.SetLocation(tzLoc)
		}
		if body.DailyDigestHour != nil {
			_ = h.store.SetSetting("daily_digest_hour", strconv.Itoa(hr))
		}
		if body.DailyDigestEnabled != nil {
			if en {
				_ = h.store.SetSetting("daily_digest_enabled", "1")
			} else {
				_ = h.store.SetSetting("daily_digest_enabled", "0")
			}
		}
		if body.Lang != nil && (*body.Lang == "en" || *body.Lang == "id") {
			if h.tgBot != nil {
				h.tgBot.SwitchLanguage(*body.Lang, user)
			} else {
				telegram.SetLanguage(*body.Lang)
				_ = h.store.SetSetting("app_lang", *body.Lang)
			}
		}
		if body.DailyDigestHour != nil || body.DailyDigestEnabled != nil {
			if h.tgBot != nil {
				h.tgBot.UpdateSchedule(hr, en)
			} else {
				telegram.SetDailySchedule(hr, en)
			}
		}
		if thChanged {
			_ = h.store.SetSetting("alert_ram_warn", strconv.FormatFloat(th.RAMWarn, 'f', 0, 64))
			_ = h.store.SetSetting("alert_ram_crit", strconv.FormatFloat(th.RAMCrit, 'f', 0, 64))
			_ = h.store.SetSetting("alert_disk_warn", strconv.FormatFloat(th.DiskWarn, 'f', 0, 64))
			_ = h.store.SetSetting("alert_disk_crit", strconv.FormatFloat(th.DiskCrit, 'f', 0, 64))
			_ = h.store.SetSetting("alert_ssl_days", strconv.Itoa(th.SSLDays))
			h.alerts.SetThresholds(th)
		}
		if body.AlertSSHLogin != nil {
			if *body.AlertSSHLogin {
				_ = h.store.SetSetting("alert_ssh_login", "1")
			} else {
				_ = h.store.SetSetting("alert_ssh_login", "0")
			}
			h.alerts.SetSSHAlertEnabled(*body.AlertSSHLogin)
		}

		h.recordAudit(user, auth.ClientIP(r), "settings.update", "hub", "ok",
			fmt.Sprintf("app=%s tz=%s lang=%s digest=%02d(%v) ram=%.0f/%.0f disk=%.0f/%.0f ssl=%dd ssh=%v",
				appName, tzName, telegram.GetConfig().Lang, hr, en, th.RAMWarn, th.RAMCrit, th.DiskWarn, th.DiskCrit, th.SSLDays, h.alerts.SSHAlertEnabled()))

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":                   true,
			"app_name":             appName,
			"default_lang":         telegram.GetConfig().Lang,
			"timezone":             tzName,
			"daily_digest_hour":    hr,
			"daily_digest_enabled": en,
			"alert_ram_warn":       th.RAMWarn,
			"alert_ram_crit":       th.RAMCrit,
			"alert_disk_warn":      th.DiskWarn,
			"alert_disk_crit":      th.DiskCrit,
			"alert_ssl_days":       th.SSLDays,
			"alert_ssh_login":      h.alerts.SSHAlertEnabled(),
			"message":              telegram.L("Settings saved successfully", "Pengaturan berhasil disimpan"),
		})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (h *Hub) handleChangePassword(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
		TOTPCode        string `json:"totp_code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if len(body.NewPassword) < 8 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("New password must be at least 8 characters", "Kata sandi baru minimal 8 karakter")})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":        true,
			"simulated": true,
			"message":   telegram.L("Demo mode: password update simulated (public demo password stays unchanged)", "Mode demo: perubahan kata sandi disimulasikan (kata sandi demo publik tetap tidak berubah)"),
		})
		return
	}
	if !h.auth.VerifyCredentials(user, body.CurrentPassword) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": telegram.L("Current password is incorrect", "Kata sandi saat ini tidak sesuai")})
		return
	}
	if h.is2FAEnabled() {
		secret, _ := h.store.GetSetting("totp_secret")
		if !auth.VerifyTOTP(secret, strings.TrimSpace(body.TOTPCode), time.Now()) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": telegram.L("Valid 6-digit 2FA code required to change password", "Kode 2FA 6 digit yang valid diperlukan untuk mengubah kata sandi")})
			return
		}
	}
	if err := h.auth.ChangePassword(body.CurrentPassword, body.NewPassword); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	h.recordAudit(user, auth.ClientIP(r), "auth.password_change", "panel", "ok", "password updated via Web UI (PBKDF2-SHA256)")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"message": telegram.L("Password updated securely. Use --reset-password on CLI if ever locked out.", "Kata sandi berhasil diperbarui. Gunakan --reset-password di CLI jika lupa sandi."),
	})
}

func (h *Hub) handleSystemBackup(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET required"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": telegram.L("SQLite backup download is disabled in demo mode", "Unduh backup SQLite dinonaktifkan pada mode demo")})
		return
	}
	tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("oci-ma-backup-%d-%s.db", time.Now().Unix(), randomHex(4)))
	defer os.Remove(tmpPath)

	if err := h.store.BackupToFile(tmpPath); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "backup failed: " + err.Error()})
		return
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "open backup failed"})
		return
	}
	defer f.Close()

	h.recordAudit(user, auth.ClientIP(r), "system.backup", "sqlite", "ok", "downloaded hot snapshot")
	fname := fmt.Sprintf("oci-monitor-anything-backup-%s.db", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/x-sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, f)
}

type exportedConfig struct {
	SchemaVersion int                    `json:"schema_version"`
	ExportedAt    string                 `json:"exported_at"`
	AppVersion    string                 `json:"app_version"`
	Settings      exportedSettings       `json:"settings"`
	Probes        []protocol.ProbeConfig `json:"probes"`
}

type exportedSettings struct {
	AppName            string  `json:"app_name"`
	DefaultLang        string  `json:"default_lang"`
	Timezone           string  `json:"timezone"`
	DailyDigestHour    int     `json:"daily_digest_hour"`
	DailyDigestEnabled bool    `json:"daily_digest_enabled"`
	AlertRAMWarn       float64 `json:"alert_ram_warn"`
	AlertRAMCrit       float64 `json:"alert_ram_crit"`
	AlertDiskWarn      float64 `json:"alert_disk_warn"`
	AlertDiskCrit      float64 `json:"alert_disk_crit"`
	AlertSSLDays       int     `json:"alert_ssl_days"`
}

func (h *Hub) handleSystemExport(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET required"})
		return
	}
	hr, en := h.tgBot.Schedule()
	th := h.alerts.Thresholds()
	rawProbes, _ := h.store.ListProbes()
	probes := make([]protocol.ProbeConfig, 0, len(rawProbes))
	for _, p := range rawProbes {
		probes = append(probes, protocol.ProbeConfig{
			Name:     p.Name,
			URL:      p.URL,
			NodeHint: p.NodeHint,
			Category: p.Category,
			Enabled:  p.Enabled,
		})
	}
	out := exportedConfig{
		SchemaVersion: 1,
		ExportedAt:    time.Now().UTC().Format(time.RFC3339),
		AppVersion:    hubVersion(),
		Settings: exportedSettings{
			AppName:            h.runtimeAppName(),
			DefaultLang:        telegram.GetConfig().Lang,
			Timezone:           h.runtimeTimezone(),
			DailyDigestHour:    hr,
			DailyDigestEnabled: en,
			AlertRAMWarn:       th.RAMWarn,
			AlertRAMCrit:       th.RAMCrit,
			AlertDiskWarn:      th.DiskWarn,
			AlertDiskCrit:      th.DiskCrit,
			AlertSSLDays:       th.SSLDays,
		},
		Probes: probes,
	}
	h.recordAudit(user, auth.ClientIP(r), "system.export", "config.json", "ok", fmt.Sprintf("%d probes", len(probes)))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="oci-monitor-anything-config.json"`)
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}

func (h *Hub) handleSystemImport(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var payload exportedConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("Invalid JSON configuration file", "Berkas konfigurasi JSON tidak valid")})
		return
	}
	if payload.SchemaVersion != 1 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("Unsupported config schema_version (expected 1)", "schema_version konfigurasi tidak didukung (harus 1)")})
		return
	}
	if len(payload.Probes) > 100 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "too many probes (max 100)"})
		return
	}

	validProbes := make([]protocol.ProbeConfig, 0, len(payload.Probes))
	rejectedProbes := 0
	for _, p := range payload.Probes {
		p.Name = strings.TrimSpace(p.Name)
		p.URL = strings.TrimSpace(p.URL)
		if p.Name == "" || p.URL == "" {
			rejectedProbes++
			continue
		}
		if err := prober.ValidateTargetURL(p.URL); err != nil {
			rejectedProbes++
			continue
		}
		if strings.TrimSpace(p.Category) == "" {
			p.Category = "app"
		}
		validProbes = append(validProbes, p)
	}

	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":              true,
			"simulated":       true,
			"imported_probes": len(validProbes),
			"rejected_probes": rejectedProbes,
			"message":         telegram.L("Demo mode: config import simulated (not persisted on public demo)", "Mode demo: impor konfigurasi disimulasikan (tidak disimpan di demo publik)"),
		})
		return
	}

	s := payload.Settings
	if name := strings.TrimSpace(s.AppName); len(name) >= 2 && len(name) <= 48 {
		_ = h.store.SetSetting("app_name", name)
		h.cfgMu.Lock()
		h.cfg.AppName = name
		h.cfgMu.Unlock()
		telegram.SetAppName(name)
	}
	if s.DefaultLang == "en" || s.DefaultLang == "id" {
		if h.tgBot != nil {
			h.tgBot.SwitchLanguage(s.DefaultLang, user)
		} else {
			telegram.SetLanguage(s.DefaultLang)
			_ = h.store.SetSetting("app_lang", s.DefaultLang)
		}
	}
	if strings.TrimSpace(s.Timezone) != "" {
		if tzName, loc, err := resolveTimezone(s.Timezone); err == nil {
			_ = h.store.SetSetting("timezone", tzName)
			h.cfgMu.Lock()
			h.cfg.Timezone = tzName
			h.cfg.Location = loc
			h.cfgMu.Unlock()
			telegram.SetLocation(loc)
		}
	}
	if s.DailyDigestHour >= 0 && s.DailyDigestHour <= 23 {
		_ = h.store.SetSetting("daily_digest_hour", strconv.Itoa(s.DailyDigestHour))
		if s.DailyDigestEnabled {
			_ = h.store.SetSetting("daily_digest_enabled", "1")
		} else {
			_ = h.store.SetSetting("daily_digest_enabled", "0")
		}
		if h.tgBot != nil {
			h.tgBot.UpdateSchedule(s.DailyDigestHour, s.DailyDigestEnabled)
		} else {
			telegram.SetDailySchedule(s.DailyDigestHour, s.DailyDigestEnabled)
		}
	}
	th := alert.NormalizeThresholds(alert.Thresholds{
		RAMWarn:  s.AlertRAMWarn,
		RAMCrit:  s.AlertRAMCrit,
		DiskWarn: s.AlertDiskWarn,
		DiskCrit: s.AlertDiskCrit,
		SSLDays:  s.AlertSSLDays,
	})
	_ = h.store.SetSetting("alert_ram_warn", strconv.FormatFloat(th.RAMWarn, 'f', 0, 64))
	_ = h.store.SetSetting("alert_ram_crit", strconv.FormatFloat(th.RAMCrit, 'f', 0, 64))
	_ = h.store.SetSetting("alert_disk_warn", strconv.FormatFloat(th.DiskWarn, 'f', 0, 64))
	_ = h.store.SetSetting("alert_disk_crit", strconv.FormatFloat(th.DiskCrit, 'f', 0, 64))
	_ = h.store.SetSetting("alert_ssl_days", strconv.Itoa(th.SSLDays))
	h.alerts.SetThresholds(th)

	added := 0
	for _, p := range validProbes {
		if inserted, err := h.store.UpsertProbeByURL(p); err == nil && inserted {
			added++
		}
	}
	if added > 0 && h.prober != nil {
		go h.prober.RunOnce(context.Background())
	}
	h.recordAudit(user, auth.ClientIP(r), "system.import", "config.json", "ok", fmt.Sprintf("added=%d rejected=%d", added, rejectedProbes))
	h.broadcastOverview()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":              true,
		"imported_probes": added,
		"rejected_probes": rejectedProbes,
		"message":         telegram.L(fmt.Sprintf("Configuration imported (%d new endpoints added)", added), fmt.Sprintf("Konfigurasi berhasil diimpor (%d endpoint baru ditambahkan)", added)),
	})
}

// handleSystemDiagnostic returns a 100% sanitized diagnostic summary safe to paste on public GitHub Issues.
// Zero IP addresses, zero hostnames, zero OCIDs, zero URLs, zero emails, and zero secrets are included.
func (h *Hub) handleSystemDiagnostic(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET required"})
		return
	}
	rawNodes, _ := h.store.ListNodes()
	nodes := h.orderNodes(rawNodes)
	finopsMap, _ := h.store.ListFinOps()
	probes, _ := h.store.ListProbeViews()
	alerts, _ := h.store.ListAlerts(100)

	probesHealthy := 0
	for _, p := range probes {
		if p.Latest != nil && p.Latest.OK {
			probesHealthy++
		}
	}
	activeAlerts := 0
	for _, a := range alerts {
		if a.Status == "active" {
			activeAlerts++
		}
	}

	type sanitizedNode struct {
		Slot          string `json:"slot"`
		Region        string `json:"region"`
		Shape         string `json:"shape,omitempty"`
		OS            string `json:"os"`
		Arch          string `json:"arch"`
		CPUCores      int    `json:"cpu_cores"`
		RAMGiB        int    `json:"ram_gib"`
		Status        string `json:"status"`
		AgentVersion  string `json:"agent_version"`
		IAMConfigured bool   `json:"iam_configured"`
		ServicesCount int    `json:"services_count"`
		DockerCount   int    `json:"docker_containers"`
	}

	h.liveMu.RLock()
	snodes := make([]sanitizedNode, 0, len(nodes))
	for i, n := range nodes {
		status := n.Status
		svcCnt, ctCnt := 0, 0
		if c := h.live[n.ID]; c != nil {
			if c.Connected {
				status = "online"
			} else if !h.cfg.DemoMode {
				status = "offline"
			}
			svcCnt = len(c.Services)
			ctCnt = len(c.Containers)
		}
		iamOK := false
		if fo := finopsMap[n.ID]; fo != nil {
			iamOK = fo.IAMConfigured
		}
		snodes = append(snodes, sanitizedNode{
			Slot:          fmt.Sprintf("node-%d", i+1),
			Region:        n.Region,
			Shape:         n.Shape,
			OS:            n.OS,
			Arch:          n.Arch,
			CPUCores:      n.CPUCores,
			RAMGiB:        int((n.RAMTotalBytes + (1 << 29)) >> 30),
			Status:        status,
			AgentVersion:  n.AgentVersion,
			IAMConfigured: iamOK,
			ServicesCount: svcCnt,
			DockerCount:   ctCnt,
		})
	}
	h.liveMu.RUnlock()

	th := h.alerts.Thresholds()
	subCount := 0
	if !h.cfg.DemoMode {
		subCount = h.store.CountPushSubscriptions()
	}

	verStr := "v" + hubVersion()
	if c := hubCommit(); c != "" {
		verStr += " (" + c + ")"
	}
	var sb strings.Builder
	sb.WriteString("```text\n")
	sb.WriteString("OCI-MonitorAnything Diagnostic Bundle (Sanitized)\n")
	sb.WriteString("=================================================\n")
	sb.WriteString(fmt.Sprintf("Hub Version   : %s\n", verStr))
	sb.WriteString(fmt.Sprintf("Runtime       : %s (%s/%s)\n", runtime.Version(), runtime.GOOS, runtime.GOARCH))
	sb.WriteString(fmt.Sprintf("Hub Uptime    : %s\n", time.Since(h.startedAt).Round(time.Second)))
	sb.WriteString(fmt.Sprintf("Mode          : demo=%v | 2fa=%v | telegram=%v | webpush_subs=%d\n",
		h.cfg.DemoMode, h.is2FAEnabled(), h.alerts.TelegramConfigured(), subCount))
	sb.WriteString(fmt.Sprintf("Thresholds    : RAM %.0f%%/%.0f%% | Disk %.0f%%/%.0f%% | SSL %dd\n",
		th.RAMWarn, th.RAMCrit, th.DiskWarn, th.DiskCrit, th.SSLDays))
	sb.WriteString(fmt.Sprintf("Endpoints     : %d/%d healthy | Active Alerts: %d\n", probesHealthy, len(probes), activeAlerts))
	sb.WriteString(fmt.Sprintf("Nodes (%d)     :\n", len(snodes)))
	for _, sn := range snodes {
		sb.WriteString(fmt.Sprintf("  - %s: status=%s region=%s shape=%s os=%q arch=%s cores=%d ram=%dGiB agent=%s iam=%v svcs=%d docker=%d\n",
			sn.Slot, sn.Status, sn.Region, sn.Shape, sn.OS, sn.Arch, sn.CPUCores, sn.RAMGiB, sn.AgentVersion, sn.IAMConfigured, sn.ServicesCount, sn.DockerCount))
	}
	sb.WriteString("```")

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"sanitized":           true,
		"generated_at":        time.Now().UTC().Format(time.RFC3339),
		"hub_version":         verStr,
		"go_version":          runtime.Version(),
		"os_arch":             runtime.GOOS + "/" + runtime.GOARCH,
		"uptime_sec":          int64(time.Since(h.startedAt).Seconds()),
		"demo_mode":           h.cfg.DemoMode,
		"two_fa_enabled":      h.is2FAEnabled(),
		"telegram_configured": h.alerts.TelegramConfigured(),
		"webpush_subs":        subCount,
		"probes_total":        len(probes),
		"probes_healthy":      probesHealthy,
		"alerts_active":       activeAlerts,
		"nodes":               snodes,
		"report":              sb.String(),
	})
}

func (h *Hub) handleSystemUpdate(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET required"})
		return
	}
	force := r.URL.Query().Get("refresh") == "1"
	info := h.refreshUpdateInfo(r.Context(), force)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"current_version":  hubVersion(),
		"commit":           hubCommit(),
		"latest_version":   info.LatestVersion,
		"latest_commit":    info.LatestCommit,
		"update_available": info.UpdateAvailable,
		"update_kind":      info.UpdateKind,
		"patch_commits":    info.PatchCommits,
		"release_url":      info.ReleaseURL,
		"check_disabled":   h.updateCheckDisabled(),
	})
}

func (h *Hub) handlePushVAPIDKey(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET required"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"enabled":       true,
			"demo_mode":     true,
			"public_key":    "",
			"subscriptions": 0,
		})
		return
	}
	if h.webpush == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"enabled":       false,
			"public_key":    "",
			"subscriptions": 0,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"enabled":       true,
		"public_key":    h.webpush.PublicKey(),
		"subscriptions": h.store.CountPushSubscriptions(),
	})
}

func (h *Hub) handlePushSubscribe(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":        true,
			"simulated": true,
			"message":   telegram.L("Demo mode: browser push subscription simulated", "Mode demo: langganan notifikasi browser disimulasikan"),
		})
		return
	}
	var body struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256DH string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid push subscription payload"})
		return
	}
	if err := webpush.ValidateSubscription(body.Endpoint, body.Keys.P256DH, body.Keys.Auth); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	ua := r.UserAgent()
	if len(ua) > 160 {
		ua = ua[:160]
	}
	if err := h.store.UpsertPushSubscription(strings.TrimSpace(body.Endpoint), strings.TrimSpace(body.Keys.P256DH), strings.TrimSpace(body.Keys.Auth), ua); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	h.recordAudit(user, auth.ClientIP(r), "push.subscribe", "webpush", "ok", fmt.Sprintf("total=%d", h.store.CountPushSubscriptions()))
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":            true,
		"subscriptions": h.store.CountPushSubscriptions(),
		"message":       telegram.L("Browser push notifications enabled on this device", "Notifikasi push browser aktif di perangkat ini"),
	})
}

func (h *Hub) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":        true,
			"simulated": true,
			"message":   telegram.L("Demo mode: browser push unsubscribed (simulated)", "Mode demo: notifikasi push browser dinonaktifkan (simulasi)"),
		})
		return
	}
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || strings.TrimSpace(body.Endpoint) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "endpoint required"})
		return
	}
	_ = h.store.DeletePushSubscription(strings.TrimSpace(body.Endpoint))
	h.recordAudit(user, auth.ClientIP(r), "push.unsubscribe", "webpush", "ok", fmt.Sprintf("remaining=%d", h.store.CountPushSubscriptions()))
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":            true,
		"subscriptions": h.store.CountPushSubscriptions(),
	})
}

func (h *Hub) handlePushTest(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":        true,
			"simulated": true,
			"sent":      1,
			"message":   telegram.L("Demo mode: Web Push test alert simulated", "Mode demo: Uji notifikasi Web Push disimulasikan"),
		})
		return
	}
	if h.webpush == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Web Push service unavailable"})
		return
	}
	sent, failed := h.webpush.Broadcast(r.Context(), webpush.NotificationPayload{
		Title:    h.runtimeAppName() + " · " + telegram.L("Test Notification", "Uji Notifikasi"),
		Body:     telegram.L("Browser push channel is working! Critical OCI alerts will appear here immediately.", "Saluran push browser berfungsi! Alert OCI kritis akan langsung muncul di sini."),
		Severity: "info",
		Tag:      "oci-ma-test",
		URL:      "/",
	})
	if sent == 0 && failed == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("No subscribed browsers yet — enable Web Push first", "Belum ada browser berlangganan — aktifkan Web Push terlebih dahulu")})
		return
	}
	h.recordAudit(user, auth.ClientIP(r), "push.test", "webpush", "ok", fmt.Sprintf("sent=%d failed=%d", sent, failed))
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      sent > 0,
		"sent":    sent,
		"failed":  failed,
		"message": telegram.L(fmt.Sprintf("Push notification delivered to %d device(s)", sent), fmt.Sprintf("Notifikasi push terkirim ke %d perangkat", sent)),
	})
}
