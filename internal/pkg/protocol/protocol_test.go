package protocol

import "testing"

func TestShellSubprotocolsPreferNew(t *testing.T) {
	got := ShellSubprotocols()
	if len(got) != 2 || got[0] != ShellSubprotocol || got[1] != ShellSubprotocolLegacy {
		t.Fatalf("ShellSubprotocols = %#v", got)
	}
}

func TestAgentSupportsTargetPreface(t *testing.T) {
	cases := map[string]bool{
		"v0.22.5":      false,
		"0.22.5":       false,
		"v0.23.0":      true,
		"v0.23.0-rc.1": true,
		"0.23.1":       true,
		"v0.24.0":      true,
		"v1.0.0":       true,
		"":             false,
		"dev":          false,
		"v0.22":        false,
	}
	for version, want := range cases {
		if got := AgentSupportsTargetPreface(version); got != want {
			t.Fatalf("AgentSupportsTargetPreface(%q) = %v, want %v", version, got, want)
		}
	}
}

func TestParseTargetPreface(t *testing.T) {
	cases := []struct {
		line   string
		target string
		ok     bool
	}{
		{line: "ONGRID-TARGET 127.0.0.1:5900\n", target: "127.0.0.1:5900", ok: true},
		{line: "NEXUS-HILBERT-TARGET 127.0.0.1:3389\n", target: "127.0.0.1:3389", ok: true},
		{line: "NEXUS-HILBERT-TARGET 127.0.0.1:5900", target: "127.0.0.1:5900", ok: true},
		{line: "ONGRID-TARGET   \n", ok: false},
		{line: "RFB 003.008\n", ok: false},
		{line: "", ok: false},
	}
	for _, tc := range cases {
		got, ok := ParseTargetPreface(tc.line)
		if got != tc.target || ok != tc.ok {
			t.Fatalf("ParseTargetPreface(%q) = (%q, %v), want (%q, %v)", tc.line, got, ok, tc.target, tc.ok)
		}
	}
}
