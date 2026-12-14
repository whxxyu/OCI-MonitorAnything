package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateWebhookSSRF(t *testing.T) {
	bad := []string{
		"http://127.0.0.1:9105/hook",
		"http://169.254.169.254/opc/v2/instance/",
		"http://10.0.0.5/internal",
		"ftp://example.com/hook",
	}
	for _, u := range bad {
		if _, _, _, err := ValidateWebhook("Test", "discord", u); err == nil {
			t.Fatalf("expected SSRF rejection for %s", u)
		}
	}
	if _, _, _, err := ValidateWebhook("X", "discord", "https://discord.com/api/webhooks/1/abc"); err == nil {
		t.Fatal("expected short name rejection")
	}
	if _, _, _, err := ValidateWebhook("Ops", "invalid", "https://discord.com/api/webhooks/1/abc"); err == nil {
		t.Fatal("expected invalid provider rejection")
	}
}

func TestBuildPayloadsAndDelivery(t *testing.T) {
	ev := Event{
		Type:     "alert",
		Severity: "critical",
		NodeID:   "oci-node-1",
		Source:   "memory",
		Title:    "Critical RAM usage",
		Detail:   "RAM at 96.2%",
		AppName:  "OCI-MonitorAnything",
		TS:       1700000000,
	}

	// Discord embed structure
	db, ct, _, err := BuildPayload("discord", ev)
	if err != nil || ct != "application/json" {
		t.Fatalf("discord build failed: %v", err)
	}
	var dp struct {
		Embeds []struct {
			Title string `json:"title"`
			Color int    `json:"color"`
		} `json:"embeds"`
	}
	if err := json.Unmarshal(db, &dp); err != nil || len(dp.Embeds) != 1 || dp.Embeds[0].Color != 0xF43F5E {
		t.Fatalf("unexpected discord embed: %s", db)
	}

	// Slack attachment structure
	sb, _, _, err := BuildPayload("slack", ev)
	if err != nil || !strings.Contains(string(sb), `"attachments"`) {
		t.Fatalf("unexpected slack payload: %s", sb)
	}

	// ntfy headers + plain text
	nb, nct, hdrs, err := BuildPayload("ntfy", ev)
	if err != nil || !strings.HasPrefix(nct, "text/plain") || hdrs["Priority"] != "urgent" || !strings.Contains(string(nb), "96.2%") {
		t.Fatalf("unexpected ntfy payload: ct=%s hdrs=%v body=%s", nct, hdrs, nb)
	}

	// End-to-end delivery against local httptest server
	var gotTitle, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTitle = r.Header.Get("Title")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	d := NewDispatcher()
	if err := d.sendToURL(context.Background(), "ntfy", srv.URL+"/my-topic", ev); err != nil {
		t.Fatalf("sendToURL failed: %v", err)
	}
	if !strings.Contains(gotTitle, "Critical RAM") || !strings.Contains(gotBody, "oci-node-1") {
		t.Fatalf("unexpected delivered ntfy request: title=%q body=%q", gotTitle, gotBody)
	}
}
