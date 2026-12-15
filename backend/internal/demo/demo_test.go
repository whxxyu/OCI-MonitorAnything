package demo

import (
	"path/filepath"
	"testing"

	"oci-monitor-anything/internal/store"
)

func TestDemoSeedAndLiveSample10Nodes(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "demo10.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	metas := Seed(st, 10)
	if len(metas) != 10 {
		t.Fatalf("expected 10 seeded demo nodes, got %d", len(metas))
	}

	for idx, meta := range metas {
		m, procs, svcs, sec := BuildLiveSample(meta, idx, 5)
		if m.CPUPct <= 0 || m.CPUPct > 100 {
			t.Fatalf("node %s invalid cpu_pct=%v", meta.ID, m.CPUPct)
		}
		if m.RAMPct <= 0 || m.RAMPct > 100 || m.RAMUsed == 0 {
			t.Fatalf("node %s invalid ram_pct=%v ram_used=%d", meta.ID, m.RAMPct, m.RAMUsed)
		}
		if m.DiskUsedPct <= 0 || m.DiskUsedPct > 100 || m.DiskUsed == 0 {
			t.Fatalf("node %s invalid disk_used_pct=%v disk_used=%d", meta.ID, m.DiskUsedPct, m.DiskUsed)
		}
		if len(procs) == 0 || len(svcs) == 0 || len(sec.ListeningPorts) == 0 {
			t.Fatalf("node %s missing procs/svcs/ports", meta.ID)
		}
	}

	ic := Interconnect(metas)
	if len(ic.Peers) != 9 {
		t.Fatalf("expected 9 interconnect peers for 10 nodes, got %d", len(ic.Peers))
	}
}
