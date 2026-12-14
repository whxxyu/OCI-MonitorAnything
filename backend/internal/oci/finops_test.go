package oci

import (
	"testing"
	"time"

	"oci-monitor-anything/internal/protocol"
)

func TestResolveAccountTier(t *testing.T) {
	cases := []struct {
		name       string
		manual     string
		limOCPU    int64
		limRAM     int64
		regions    int
		ocpuUsed   float64
		ramUsed    float64
		costMTD    float64
		costYest   float64
		wantTier   string
		wantSource string
	}{
		{"manual free", "free", 80, 512, 2, 4, 24, 0, 0, "free", "manual"},
		{"manual free_tier alias", "free_tier", 80, 512, 2, 4, 24, 0, 0, "free", "manual"},
		{"manual auto falls through", "auto", 0, 0, 1, 2, 12, 0, 0, "free", "auto-default"},
		{"manual payg", "payg", 2, 12, 1, 2, 12, 0, 0, "payg", "manual"},
		{"limits api free", "", 2, 12, 1, 2, 12, 0, 0, "free", "limits-api"},
		{"limits api payg", "", 80, 512, 1, 1, 6, 0, 0, "payg", "limits-api"},
		{"limits api ram free", "", 0, 12, 1, 1, 6, 0, 0, "free", "limits-api"},
		{"auto capacity payg 4/24", "", 0, 0, 1, 4, 24, 0, 0, "payg", "auto-capacity"},
		{"auto capacity payg 3/18", "", 0, 0, 1, 3, 18, 0, 0, "payg", "auto-capacity"},
		{"auto regions payg", "", 0, 0, 2, 2, 12, 0, 0, "payg", "auto-regions"},
		{"auto spend payg", "", 0, 0, 1, 2, 12, 0.50, 0, "payg", "auto-spend"},
		{"auto default free 2/12", "", 0, 0, 1, 2, 12, 0, 0, "free", "auto-default"},
		{"auto default free 1/6", "", 0, 0, 1, 1, 6, 0, 0, "free", "auto-default"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotTier, gotSrc := resolveAccountTier(tc.manual, tc.limOCPU, tc.limRAM, tc.regions, tc.ocpuUsed, tc.ramUsed, tc.costMTD, tc.costYest)
			if gotTier != tc.wantTier || gotSrc != tc.wantSource {
				t.Fatalf("got (%s, %s), want (%s, %s)", gotTier, gotSrc, tc.wantTier, tc.wantSource)
			}
		})
	}
}

func TestApplyAccountTierRecalculatesA1Hours(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	// 396 hours remaining in December; 1000 + 4*396 = 2,584 OCPU-h (ok for PAYG 3,000, warn for Free 1,500)
	sec := BuildA1HoursSection(1000, 6000, 4, 24, 3000, 18000, now)
	snap := protocol.FinOpsSnapshot{
		NodeID:     "test-node",
		Account:    "payg",
		OCPULimit:  4,
		RAMGBLimit: 24,
		Sections:   []protocol.FinOpsSection{*sec},
	}

	// Switch to Free Tier (2/12 · 1,500/9,000h) — projected 2,584 / 15,504 should become "warn"
	ApplyAccountTier(&snap, "free", "manual")
	if snap.Account != "free" || snap.OCPULimit != 2 || snap.RAMGBLimit != 12 {
		t.Fatalf("unexpected limits after free override: %+v", snap)
	}
	if snap.Sections[0].Rows[0].Cells[3] != "1,500" || snap.Sections[0].Rows[0].Status != "warn" {
		t.Fatalf("expected OCPU-h limit 1,500 + warn, got %+v", snap.Sections[0].Rows[0])
	}
	if snap.Sections[0].Rows[1].Cells[3] != "9,000" || snap.Sections[0].Rows[1].Status != "warn" {
		t.Fatalf("expected GB-h limit 9,000 + warn, got %+v", snap.Sections[0].Rows[1])
	}

	// Switch back to PAYG (4/24 · 3,000/18,000h) — should become "ok"
	ApplyAccountTier(&snap, "payg", "manual")
	if snap.Account != "payg" || snap.OCPULimit != 4 || snap.RAMGBLimit != 24 {
		t.Fatalf("unexpected limits after payg override: %+v", snap)
	}
	if snap.Sections[0].Rows[0].Cells[3] != "3,000" || snap.Sections[0].Rows[0].Status != "ok" {
		t.Fatalf("expected OCPU-h limit 3,000 + ok, got %+v", snap.Sections[0].Rows[0])
	}
}

func TestBuildA1HoursSectionProjectionPrecision(t *testing.T) {
	// 1. Mid-month launch: Dec 13 13:24 UTC -> 442.6h remaining in Dec (31d = 744h)
	midDec := time.Date(2026, 12, 13, 13, 24, 0, 0, time.UTC)
	sec := BuildA1HoursSection(695, 4170, 4, 24, 3000, 18000, midDec)
	// 695 + 4*442.6 = 2465.4 -> 2465; 4170 + 24*442.6 = 14792.4 -> 14792
	if got := sec.Rows[0].Values["projected"].(float64); got != 2465 {
		t.Fatalf("mid-month OCPU projected = %.0f, want 2465", got)
	}
	if got := sec.Rows[1].Values["projected"].(float64); got != 14792 {
		t.Fatalf("mid-month GB projected = %.0f, want 14792", got)
	}
	if sec.Rows[0].Status != "ok" || sec.Rows[1].Status != "ok" {
		t.Fatalf("expected ok status under PAYG limits, got %s / %s", sec.Rows[0].Status, sec.Rows[1].Status)
	}

	// 2. Full-month 24/7 Free Tier (2 OCPU / 12 GB) in 31-day month = 1,488 / 8,928 (<= 1,500 / 9,000 -> ok)
	dec16 := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC) // 360h elapsed, 384h left
	secFree := BuildA1HoursSection(720, 4320, 2, 12, 1500, 9000, dec16)
	if got := secFree.Rows[0].Values["projected"].(float64); got != 1488 {
		t.Fatalf("full-month free OCPU projected = %.0f, want 1488", got)
	}
	if secFree.Rows[0].Status != "ok" || secFree.Rows[1].Status != "ok" {
		t.Fatalf("expected ok for 2C/12G Free Tier full month, got %s / %s", secFree.Rows[0].Status, secFree.Rows[1].Status)
	}

	// 3. Over-provisioned 6 OCPU scaled up late in month -> must trigger warn!
	dec25 := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC) // 168h left
	secOver := BuildA1HoursSection(2200, 13200, 6, 36, 3000, 18000, dec25)
	// 2200 + 6*168 = 3208 > 3000
	if got := secOver.Rows[0].Values["projected"].(float64); got != 3208 {
		t.Fatalf("over-provisioned OCPU projected = %.0f, want 3208", got)
	}
	if secOver.Rows[0].Status != "warn" || secOver.Rows[1].Status != "warn" {
		t.Fatalf("expected warn for over-provisioned 6C/36G, got %s / %s", secOver.Rows[0].Status, secOver.Rows[1].Status)
	}

	// 4. Fallback to linear extrapolation when running capacity is 0
	secFallback := BuildA1HoursSection(1440, 8640, 0, 0, 3000, 18000, dec16)
	// 1440 / 15 * 31 = 2976
	if got := secFallback.Rows[0].Values["projected"].(float64); got != 2976 {
		t.Fatalf("fallback OCPU projected = %.0f, want 2976", got)
	}
}
