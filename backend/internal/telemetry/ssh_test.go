package telemetry

import "testing"

func TestParseWOutput(t *testing.T) {
	raw := "root     pts/0    198.51.100.10    18:59   44.00s  0.03s  0.03s -bash\n" +
		"ubuntu   pts/1    203.0.113.5      19:01    2.00s  0.01s  0.01s tmux attach\n" +
		"root              203.0.113.92     23:43           0.00s  0.01s sshd-session: root [priv]\n"
	got := parseWOutput(raw)
	if len(got) != 3 {
		t.Fatalf("expected 3 sessions, got %d", len(got))
	}
	if got[0].User != "root" || got[0].TTY != "pts/0" || got[0].From != "198.51.100.10" || got[0].LoginTime != "18:59" {
		t.Fatalf("unexpected session[0]: %+v", got[0])
	}
	if got[1].User != "ubuntu" || got[1].TTY != "pts/1" || got[1].From != "203.0.113.5" {
		t.Fatalf("unexpected session[1]: %+v", got[1])
	}
	if got[2].User != "root" || got[2].TTY != "notty" || got[2].From != "203.0.113.92" || got[2].LoginTime != "23:43" {
		t.Fatalf("unexpected blank-TTY Ubuntu 24.04 session[2]: %+v", got[2])
	}
}

func TestParseEstablishedSSHD_AuthenticatedOnly(t *testing.T) {
	raw := `0 0 10.0.0.10:22 198.51.100.44:64929 users:(("sshd-session",pid=188927,fd=9),("sshd-session",pid=188918,fd=9))
0 0 10.0.0.10:22 198.51.100.99:40514 users:(("sshd-session",pid=120824,fd=9),("sshd-session",pid=120750,fd=9))
0 0 10.0.0.10:22 203.0.113.71:41516 users:(("sshd-session",pid=203779,fd=4),("sshd-session",pid=203778,fd=4))
0 0 10.0.0.10:22 203.0.113.72:51234 users:(("sshd-session",pid=204001,fd=4))
0 0 10.0.0.10:443 203.0.113.9:51111 users:(("nginx",pid=1001,fd=12))`

	cmds := map[string]string{
		"188927": "sshd-session: root@pts/0",
		"188918": "sshd-session: root [priv]",
		"120824": "sshd-session: root@notty",
		"120750": "sshd-session: root [priv]",
		// Brute-force pre-auth connection: only [priv] and [net] exist, NO user@tty child
		"203778": "sshd-session: root [priv]",
		"203779": "sshd-session: root [net]",
		// Unauthenticated initial handshake
		"204001": "sshd-session: [accepted]",
	}

	got := parseEstablishedSSHD(raw, func(pid string) (string, string, string) {
		u, tty := parseSSHDProcCmdline(cmds[pid])
		return u, tty, "18:59"
	})

	if len(got) != 2 {
		t.Fatalf("expected exactly 2 authenticated sessions (ignoring pre-auth probes), got %d: %+v", len(got), got)
	}
	if got[0].User != "root" || got[0].TTY != "pts/0" || got[0].From != "198.51.100.44" || got[0].LoginTime != "18:59" {
		t.Fatalf("unexpected session[0]: %+v", got[0])
	}
	if got[1].User != "root" || got[1].TTY != "notty" || got[1].From != "198.51.100.99" {
		t.Fatalf("unexpected session[1]: %+v", got[1])
	}
}
