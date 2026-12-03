package protocol

import "testing"

func TestShellSubprotocols(t *testing.T) {
	got := ShellSubprotocols()
	if len(got) != 1 || got[0] != ShellSubprotocol {
		t.Fatalf("ShellSubprotocols = %#v", got)
	}
}

func TestParseTargetPreface(t *testing.T) {
	cases := []struct {
		line   string
		target string
		ok     bool
	}{
		{line: "NEXUS-HILBERT-TARGET 127.0.0.1:3389\n", target: "127.0.0.1:3389", ok: true},
		{line: "NEXUS-HILBERT-TARGET 127.0.0.1:5900", target: "127.0.0.1:5900", ok: true},
		{line: "ONGRID-TARGET 127.0.0.1:5900\n", ok: false},
		{line: "NEXUS-HILBERT-TARGET   \n", ok: false},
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
