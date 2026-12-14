package telemetry

import "testing"

func TestParseWOutput(t *testing.T) {
	raw := "root     pts/0    198.51.100.10    18:59   44.00s  0.03s  0.03s -bash\n" +
		"ubuntu   pts/1    203.0.113.5      19:01    2.00s  0.01s  0.01s tmux attach\n"
	got := parseWOutput(raw)
	if len(got) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(got))
	}
	if got[0].User != "root" || got[0].TTY != "pts/0" || got[0].From != "198.51.100.10" || got[0].LoginTime != "18:59" {
		t.Fatalf("unexpected session[0]: %+v", got[0])
	}
	if got[1].User != "ubuntu" || got[1].TTY != "pts/1" || got[1].From != "203.0.113.5" {
		t.Fatalf("unexpected session[1]: %+v", got[1])
	}
}

func TestParseEstablishedSSHD(t *testing.T) {
	raw := `0 0 10.0.0.10:22 198.51.100.44:64929 users:(("sshd-session",pid=188927,fd=9),("sshd-session",pid=188918,fd=9))
0 0 10.0.0.10:443 203.0.113.9:51111 users:(("nginx",pid=1001,fd=12))`
	got := parseEstablishedSSHD(raw, func(pid string) (string, string, string) {
		if pid == "188927" {
			u, tty := parseSSHDProcCmdline("sshd-session: root@pts/0")
			return u, tty, "18:59"
		}
		u, tty := parseSSHDProcCmdline("sshd-session: root [priv]")
		return u, tty, "18:59"
	})
	if len(got) != 1 {
		t.Fatalf("expected 1 sshd session, got %d", len(got))
	}
	if got[0].User != "root" || got[0].TTY != "pts/0" || got[0].From != "198.51.100.44" || got[0].LoginTime != "18:59" {
		t.Fatalf("unexpected sshd session: %+v", got[0])
	}
}
