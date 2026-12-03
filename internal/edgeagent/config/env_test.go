package config

import (
	"testing"
	"time"
)

func TestEdgeEnvironmentParsing(t *testing.T) {
	const key = "NEXUS_HILBERT_TEST_ENV_VALUE"
	for _, raw := range []string{"1", "true", " T ", "yes", "y", "on", "enabled"} {
		t.Setenv(key, raw)
		if !EnvBool(key, false) {
			t.Fatalf("rejected true alias %q", raw)
		}
	}
	for _, raw := range []string{"0", "false", " F ", "no", "n", "off", "disabled"} {
		t.Setenv(key, raw)
		if EnvBool(key, true) {
			t.Fatalf("rejected false alias %q", raw)
		}
	}
	for _, raw := range []string{"", "invalid"} {
		t.Setenv(key, raw)
		if !EnvBool(key, true) || EnvBool(key, false) {
			t.Fatalf("lost boolean fallback for %q", raw)
		}
	}
	for _, raw := range []string{"", "bad", "0", "-1"} {
		t.Setenv(key, raw)
		if EnvInt(key, 7) != 7 || EnvDuration(key, time.Minute) != time.Minute {
			t.Fatalf("lost positive-number fallback for %q", raw)
		}
	}
	t.Setenv(key, " 5 ")
	if EnvInt(key, 7) != 5 {
		t.Fatal("integer whitespace was not trimmed")
	}
	t.Setenv(key, " 5s ")
	if EnvDuration(key, time.Minute) != 5*time.Second {
		t.Fatal("duration whitespace was not trimmed")
	}
	t.Setenv(key, " ")
	if EnvOr(key, "default") != " " {
		t.Fatal("string whitespace must remain unchanged")
	}
	t.Setenv(key, "")
	if EnvOr(key, "default") != "default" {
		t.Fatal("missing string fallback")
	}
}

func TestEdgeEnvHelpersReadNewPrefix(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_TEST_ENV_NOTIFY", "enabled")
	if !EnvBool("NEXUS_HILBERT_TEST_ENV_NOTIFY", false) {
		t.Fatal("EnvBool did not read the new prefix")
	}

	t.Setenv("NEXUS_HILBERT_TEST_ENV_COUNT", "0")
	if EnvInt("NEXUS_HILBERT_TEST_ENV_COUNT", 7) != 7 {
		t.Fatal("EnvInt lost positive fallback for the new prefix")
	}

	t.Setenv("NEXUS_HILBERT_TEST_ENV_WAIT", "-1s")
	if EnvDuration("NEXUS_HILBERT_TEST_ENV_WAIT", time.Minute) != time.Minute {
		t.Fatal("EnvDuration lost positive fallback for the new prefix")
	}

	t.Setenv("NEXUS_HILBERT_TEST_ENV_STR", "new")
	if EnvOr("NEXUS_HILBERT_TEST_ENV_STR", "default") != "new" {
		t.Fatal("EnvOr did not read the new prefix")
	}
}
