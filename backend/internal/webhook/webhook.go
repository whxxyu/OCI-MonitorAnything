package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"oci-monitor-anything/internal/prober"
	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/store"
)

// Event represents a normalized alert or recovery event sent to external webhook channels.
type Event struct {
	Type        string `json:"event"` // "alert" | "resolved" | "test"
	Severity    string `json:"severity"`
	NodeID      string `json:"node_id"`
	Source      string `json:"source"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	AppName     string `json:"app_name"`
	DurationSec int64  `json:"duration_sec,omitempty"`
	TS          int64  `json:"ts"`
}

// ValidateWebhook validates provider name, label, and SSRF-safe HTTP(S) endpoint URL.
func ValidateWebhook(name, provider, rawURL string) (string, string, string, error) {
	name = strings.TrimSpace(name)
	if len(name) < 2 || len(name) > 48 {
		return "", "", "", fmt.Errorf("webhook name must be 2–48 characters")
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	switch provider {
	case "discord", "slack", "ntfy", "generic":
	default:
		return "", "", "", fmt.Errorf("provider must be discord, slack, ntfy, or generic")
	}
	rawURL = strings.TrimSpace(rawURL)
	if err := prober.ValidateTargetURL(rawURL); err != nil {
		return "", "", "", fmt.Errorf("webhook URL rejected: %w", err)
	}
	return name, provider, rawURL, nil
}

// Dispatcher sends SSRF-guarded webhook notifications to Discord, Slack, ntfy.sh, and Generic endpoints.
type Dispatcher struct {
	httpClient *http.Client
}

func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 2 {
					return fmt.Errorf("too many redirects")
				}
				return prober.ValidateTargetURL(req.URL.String())
			},
		},
	}
}

// Broadcast dispatches an event to all enabled webhooks stored in SQLite.
func (d *Dispatcher) Broadcast(ctx context.Context, st *store.Store, ev Event) (sent, failed int) {
	if d == nil || st == nil {
		return 0, 0
	}
	hooks, err := st.ListWebhooks()
	if err != nil || len(hooks) == 0 {
		return 0, 0
	}
	if ev.TS == 0 {
		ev.TS = time.Now().Unix()
	}
	for _, h := range hooks {
		if !h.Enabled {
			continue
		}
		if err := d.Send(ctx, h, ev); err != nil {
			failed++
		} else {
			sent++
		}
	}
	return sent, failed
}

// Send delivers a single formatted webhook event after SSRF validation.
func (d *Dispatcher) Send(ctx context.Context, hook protocol.WebhookConfig, ev Event) error {
	if err := prober.ValidateTargetURL(hook.URL); err != nil {
		return err
	}
	return d.sendToURL(ctx, hook.Provider, hook.URL, ev)
}

func (d *Dispatcher) sendToURL(ctx context.Context, provider, targetURL string, ev Event) error {
	if ev.TS == 0 {
		ev.TS = time.Now().Unix()
	}
	if strings.TrimSpace(ev.AppName) == "" {
		ev.AppName = "OCI-MonitorAnything"
	}

	body, contentType, extraHeaders, err := BuildPayload(provider, ev)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "OCI-MonitorAnything-Webhook/1.1")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// BuildPayload encodes provider-specific rich payloads for Discord, Slack, ntfy, or Generic JSON.
func BuildPayload(provider string, ev Event) (body []byte, contentType string, headers map[string]string, err error) {
	headers = map[string]string{}
	nodeLabel := ev.NodeID
	if nodeLabel == "" {
		nodeLabel = "fleet"
	}
	tsISO := time.Unix(ev.TS, 0).UTC().Format(time.RFC3339)

	switch strings.ToLower(provider) {
	case "discord":
		color := 0x38BDF8 // sky (info / resolved)
		if ev.Type != "resolved" {
			if ev.Severity == "critical" {
				color = 0xF43F5E // rose
			} else if ev.Severity == "warning" {
				color = 0xF59E0B // amber
			}
		}
		prefix := "Alert"
		if ev.Type == "resolved" {
			prefix = "Resolved"
		} else if ev.Type == "test" {
			prefix = "Test"
		}
		fields := []map[string]interface{}{
			{"name": "Server", "value": "`" + nodeLabel + "`", "inline": true},
			{"name": "Severity", "value": strings.ToUpper(ev.Severity), "inline": true},
			{"name": "Source", "value": ev.Source, "inline": true},
		}
		if ev.DurationSec > 0 {
			fields = append(fields, map[string]interface{}{"name": "Duration", "value": fmtDurationShort(ev.DurationSec), "inline": true})
		}
		payload := map[string]interface{}{
			"username": ev.AppName,
			"embeds": []map[string]interface{}{
				{
					"title":       fmt.Sprintf("[%s] %s", prefix, ev.Title),
					"description": ev.Detail,
					"color":       color,
					"fields":      fields,
					"footer":      map[string]string{"text": ev.AppName + " · OCI Control Plane"},
					"timestamp":   tsISO,
				},
			},
		}
		b, e := json.Marshal(payload)
		return b, "application/json", headers, e

	case "slack":
		color := "#38bdf8"
		if ev.Type != "resolved" {
			if ev.Severity == "critical" {
				color = "#f43f5e"
			} else if ev.Severity == "warning" {
				color = "#f59e0b"
			}
		}
		fields := []map[string]interface{}{
			{"title": "Server", "value": nodeLabel, "short": true},
			{"title": "Severity", "value": strings.ToUpper(ev.Severity), "short": true},
		}
		if ev.DurationSec > 0 {
			fields = append(fields, map[string]interface{}{"title": "Duration", "value": fmtDurationShort(ev.DurationSec), "short": true})
		}
		payload := map[string]interface{}{
			"text": fmt.Sprintf("*%s* — %s", ev.AppName, ev.Title),
			"attachments": []map[string]interface{}{
				{
					"color":  color,
					"title":  ev.Title,
					"text":   ev.Detail,
					"fields": fields,
					"footer": ev.AppName,
					"ts":     ev.TS,
				},
			},
		}
		b, e := json.Marshal(payload)
		return b, "application/json", headers, e

	case "ntfy":
		priority := "default"
		tags := "bell"
		if ev.Type == "resolved" {
			tags = "white_check_mark"
		} else if ev.Severity == "critical" {
			priority = "urgent"
			tags = "rotating_light"
		} else if ev.Severity == "warning" {
			priority = "high"
			tags = "warning"
		}
		headers["Title"] = sanitizeHeader(fmt.Sprintf("%s · %s", ev.AppName, ev.Title))
		headers["Priority"] = priority
		headers["Tags"] = tags
		msg := fmt.Sprintf("Server: %s | Source: %s\n%s", nodeLabel, ev.Source, ev.Detail)
		if ev.DurationSec > 0 {
			msg += fmt.Sprintf("\nDuration: %s", fmtDurationShort(ev.DurationSec))
		}
		return []byte(msg), "text/plain; charset=utf-8", headers, nil

	default: // generic JSON
		b, e := json.Marshal(ev)
		return b, "application/json", headers, e
	}
}

func sanitizeHeader(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 180 {
		return s[:180]
	}
	return s
}

func fmtDurationShort(sec int64) string {
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	if sec < 3600 {
		return fmt.Sprintf("%dm %ds", sec/60, sec%60)
	}
	return fmt.Sprintf("%dh %dm", sec/3600, (sec%3600)/60)
}
