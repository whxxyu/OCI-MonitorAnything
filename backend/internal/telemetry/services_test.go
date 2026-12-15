package telemetry

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDiscoverCustomSystemdUnits(t *testing.T) {
	dir := t.TempDir()

	// Regular user app units -> MUST be discovered
	for _, name := range []string{
		"myapp.service",
		"api-gateway.service",
		"oci-monitor-anything-demo.service",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("[Unit]\nDescription=test\n"), 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	// Noise, templates, non-service files -> MUST be skipped
	for _, name := range []string{
		"snap.oracle-cloud-agent.service",
		"systemd-resolved.service",
		"dbus-org.freedesktop.resolve1.service",
		"worker@.service",
		"backup.timer",
		"README.txt",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("noise\n"), 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	// Symlinks (OS aliases & masked /dev/null links) -> MUST be skipped
	_ = os.Symlink("/dev/null", filepath.Join(dir, "masked-app.service"))
	_ = os.Symlink("/usr/lib/systemd/system/rsyslog.service", filepath.Join(dir, "syslog.service"))

	got := discoverCustomSystemdUnits(dir)
	want := []string{
		"api-gateway.service",
		"myapp.service",
		"oci-monitor-anything-demo.service",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("discoverCustomSystemdUnits mismatch:\n got: %v\nwant: %v", got, want)
	}

	// Deleting a unit file removes it on the next scan
	if err := os.Remove(filepath.Join(dir, "myapp.service")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	got2 := discoverCustomSystemdUnits(dir)
	want2 := []string{"api-gateway.service", "oci-monitor-anything-demo.service"}
	if !reflect.DeepEqual(got2, want2) {
		t.Fatalf("after delete mismatch:\n got: %v\nwant: %v", got2, want2)
	}
}

func TestSummarizeJournalVacuum(t *testing.T) {
	rawZero := `Vacuuming done, freed 0B of archived journals from /run/log/journal.
Vacuuming done, freed 0B of archived journals from /var/log/journal.
Vacuuming done, freed 0B of archived journals from /var/log/journal/00000000000000000000000000000000.`
	usage := "Archived and active journals take up 198M in the file system."
	got := summarizeJournalVacuum(rawZero, usage)
	want := "Already under 200M limit (current size: 198M, freed 0B)"
	if got != want {
		t.Fatalf("zero freed mismatch:\n got: %q\nwant: %q", got, want)
	}

	rawFreed := `Vacuuming done, freed 12.0M of archived journals from /run/log/journal.
Vacuuming done, freed 30.5M of archived journals from /var/log/journal/00000000000000000000000000000000.`
	got2 := summarizeJournalVacuum(rawFreed, "Archived and active journals take up 184.0M in the file system.")
	want2 := "Freed 42.5M of archived journals (current size: 184.0M)"
	if got2 != want2 {
		t.Fatalf("positive freed mismatch:\n got: %q\nwant: %q", got2, want2)
	}
}
