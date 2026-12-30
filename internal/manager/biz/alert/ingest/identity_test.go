package ingest

import (
	"testing"
	"time"
)

func TestSignalKeyCanonicalIdentity(t *testing.T) {
	base := map[string]string{
		"alertname": "MySQLInstanceDown",
		"severity":  "disaster",
		"instance":  "db-01",
	}
	reordered := map[string]string{
		"instance":  "db-01",
		"severity":  "disaster",
		"alertname": "MySQLInstanceDown",
	}
	k1 := SignalKey("default", "origin-a", "cluster-a", base)
	if k1 != SignalKey("default", "origin-a", "cluster-a", reordered) {
		t.Fatal("label order must not affect signal key")
	}
	if len(k1) != 64 {
		t.Fatalf("signal key length = %d, want 64 hex", len(k1))
	}
	if k1 == SignalKey("default", "origin-b", "cluster-a", base) {
		t.Fatal("origin must be part of identity")
	}
	if k1 == SignalKey("default", "origin-a", "cluster-b", base) {
		t.Fatal("cluster must be part of identity")
	}
	if k1 == SignalKey("other", "origin-a", "cluster-a", base) {
		t.Fatal("domain must be part of identity")
	}
	if k1 == SignalKey("default", "origin-a", "cluster-a", map[string]string{
		"alertname": "MySQLInstanceDown",
		"severity":  "disaster",
		"instance":  "db-02",
	}) {
		t.Fatal("label value must affect identity")
	}
	if k1 == SignalKey("default", "origin-a", "cluster-a", map[string]string{
		"alertname": "mysqlInstanceDown",
		"severity":  "disaster",
		"instance":  "db-01",
	}) {
		t.Fatal("label values must stay case-sensitive")
	}
	// Length-prefix encoding must prevent run-together collisions.
	if SignalKey("d", "o", "c", map[string]string{"a": "bc"}) == SignalKey("d", "o", "c", map[string]string{"ab": "c"}) {
		t.Fatal("canonical encoding is ambiguous")
	}
}

func TestEpisodeKeyUsesExactUTCInstant(t *testing.T) {
	signal := SignalKey("default", "origin-a", "cluster-a", map[string]string{"alertname": "X"})
	utc := time.Date(2026, 12, 29, 8, 0, 0, 123456789, time.UTC)
	offset := utc.In(time.FixedZone("UTC+2", 2*3600))
	if EpisodeKey(signal, utc) != EpisodeKey(signal, offset) {
		t.Fatal("same instant with different timezone must share episode key")
	}
	if EpisodeKey(signal, utc) == EpisodeKey(signal, utc.Add(time.Nanosecond)) {
		t.Fatal("different nanoseconds must produce different episode key")
	}
	if EpisodeKey(signal, utc) == EpisodeKey(signal, utc.Add(time.Second)) {
		t.Fatal("different seconds must produce different episode key")
	}
}
