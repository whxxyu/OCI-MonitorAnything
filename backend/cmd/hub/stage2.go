package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"oci-monitor-anything/internal/auth"
	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/telegram"
	"oci-monitor-anything/internal/webhook"
)

func (h *Hub) handleWebhooks(w http.ResponseWriter, r *http.Request, user string) {
	switch r.Method {
	case http.MethodGet:
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"demo_mode": true,
				"webhooks": []protocol.WebhookConfig{
					{
						ID:        1,
						Name:      "Ops Discord (Demo)",
						Provider:  "discord",
						URL:       "https://discord.com/api/webhooks/0000000000/demo-token",
						Enabled:   true,
						CreatedTS: time.Now().Unix() - 86400,
					},
				},
			})
			return
		}
		list, err := h.store.ListWebhooks()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"webhooks": list})

	case http.MethodPost:
		var body struct {
			Name     string `json:"name"`
			Provider string `json:"provider"`
			URL      string `json:"url"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
			return
		}
		name, provider, targetURL, err := webhook.ValidateWebhook(body.Name, body.Provider, body.URL)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusCreated, map[string]interface{}{
				"ok":        true,
				"simulated": true,
				"id":        99,
				"message":   telegram.L("Demo mode: webhook channel simulated (not saved on public demo)", "Mode demo: saluran webhook disimulasikan (tidak disimpan di demo publik)"),
			})
			return
		}
		id, err := h.store.CreateWebhook(protocol.WebhookConfig{
			Name:     name,
			Provider: provider,
			URL:      targetURL,
			Enabled:  true,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		h.recordAudit(user, auth.ClientIP(r), "webhook.create", fmt.Sprintf("%s (%s)", name, provider), "ok", "")
		writeJSON(w, http.StatusCreated, map[string]interface{}{
			"ok":      true,
			"id":      id,
			"message": telegram.L("Webhook channel added", "Saluran webhook berhasil ditambahkan"),
		})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (h *Hub) handleWebhookItem(w http.ResponseWriter, r *http.Request, user string) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/webhooks/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid webhook id"})
		return
	}
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid webhook id"})
		return
	}

	// DELETE /api/webhooks/{id}
	if len(parts) == 1 && r.Method == http.MethodDelete {
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"ok":        true,
				"simulated": true,
				"message":   telegram.L("Demo mode: webhook removal simulated", "Mode demo: penghapusan webhook disimulasikan"),
			})
			return
		}
		if err := h.store.DeleteWebhook(id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		h.recordAudit(user, auth.ClientIP(r), "webhook.delete", fmt.Sprintf("webhook#%d", id), "ok", "")
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":      true,
			"message": telegram.L("Webhook channel removed", "Saluran webhook dihapus"),
		})
		return
	}

	// POST /api/webhooks/{id}/test
	if len(parts) == 2 && parts[1] == "test" && r.Method == http.MethodPost {
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"ok":        true,
				"simulated": true,
				"message":   telegram.L("Demo mode: webhook test delivery simulated", "Mode demo: uji pengiriman webhook disimulasikan"),
			})
			return
		}
		hook, err := h.store.GetWebhook(id)
		if err != nil || hook == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "webhook not found"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		err = h.webhooks.Send(ctx, *hook, webhook.Event{
			Type:     "test",
			Severity: "info",
			NodeID:   "hub",
			Source:   "webhook-test",
			Title:    telegram.L("Webhook Channel Verified", "Saluran Webhook Terverifikasi"),
			Detail:   telegram.L("Test notification from "+h.runtimeAppName()+". Critical & warning alerts will be delivered here.", "Notifikasi uji dari "+h.runtimeAppName()+". Alert kritis & peringatan akan dikirim ke sini."),
			AppName:  h.runtimeAppName(),
			TS:       time.Now().Unix(),
		})
		if err != nil {
			h.recordAudit(user, auth.ClientIP(r), "webhook.test", hook.Name, "failed", err.Error())
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		h.recordAudit(user, auth.ClientIP(r), "webhook.test", hook.Name, "ok", hook.Provider)
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":      true,
			"message": telegram.L("Test message delivered to "+hook.Name, "Pesan uji terkirim ke "+hook.Name),
		})
		return
	}

	writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
}

func (h *Hub) handleMaintenance(w http.ResponseWriter, r *http.Request, user string) {
	switch r.Method {
	case http.MethodGet:
		windows, err := h.store.ListActiveMaintenanceWindows()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"windows": windows})

	case http.MethodPost:
		var body struct {
			Scope           string `json:"scope"`
			DurationMinutes int    `json:"duration_minutes"`
			Reason          string `json:"reason"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
			return
		}
		scope := strings.TrimSpace(body.Scope)
		if scope == "" {
			scope = "all"
		}
		mins := body.DurationMinutes
		if mins < 5 || mins > 7*24*60 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "duration_minutes must be between 5 and 10080"})
			return
		}
		reason := strings.TrimSpace(body.Reason)
		if len(reason) > 120 {
			reason = reason[:120]
		}
		if reason == "" {
			reason = telegram.L("Scheduled maintenance", "Pemeliharaan terjadwal")
		}

		now := time.Now().Unix()
		ends := now + int64(mins)*60
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusCreated, map[string]interface{}{
				"ok":        true,
				"simulated": true,
				"message":   telegram.L(fmt.Sprintf("Demo mode: alert silence (%dm for %s) simulated", mins, scope), fmt.Sprintf("Mode demo: jeda alert (%d mnt untuk %s) disimulasikan", mins, scope)),
			})
			return
		}
		id, err := h.store.CreateMaintenanceWindow(scope, reason, now, ends, user)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		h.recordAudit(user, auth.ClientIP(r), "maintenance.start", scope, "ok", fmt.Sprintf("%dm · %s", mins, reason))
		h.broadcastOverview()
		writeJSON(w, http.StatusCreated, map[string]interface{}{
			"ok":      true,
			"id":      id,
			"ends_at": ends,
			"message": telegram.L(fmt.Sprintf("Alerts silenced for %s (%d min)", scope, mins), fmt.Sprintf("Notifikasi alert dijeda untuk %s (%d menit)", scope, mins)),
		})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (h *Hub) handleMaintenanceItem(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodDelete {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "DELETE required"})
		return
	}
	idStr := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/maintenance/"), "/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":        true,
			"simulated": true,
			"message":   telegram.L("Demo mode: maintenance end simulated", "Mode demo: akhir maintenance disimulasikan"),
		})
		return
	}
	if err := h.store.DeleteMaintenanceWindow(id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	h.recordAudit(user, auth.ClientIP(r), "maintenance.end", fmt.Sprintf("window#%d", id), "ok", "")
	h.broadcastOverview()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"message": telegram.L("Maintenance silence ended", "Mode maintenance diakhiri"),
	})
}
