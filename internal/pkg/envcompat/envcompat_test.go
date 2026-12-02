package envcompat

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.Run()
}

func TestLookupPrefersNewOverLegacy(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("NEXUS_HILBERT_PREFER", "new")
	t.Setenv("ONGRID_PREFER", "old")

	value, ok, source := Lookup("PREFER")
	if value != "new" || !ok || source != "new" {
		t.Fatalf("Lookup = (%q, %v, %q), want (new, true, new)", value, ok, source)
	}
}

func TestLookupFallsBackToLegacy(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("ONGRID_FALLBACK", "old")

	value, ok, source := Lookup("FALLBACK")
	if value != "old" || !ok || source != "legacy" {
		t.Fatalf("Lookup = (%q, %v, %q), want (old, true, legacy)", value, ok, source)
	}
}

func TestLookupDefault(t *testing.T) {
	resetWarningsForTest()

	value, ok, source := Lookup("NOT_SET_ANYWHERE")
	if value != "" || ok || source != "default" {
		t.Fatalf("Lookup = (%q, %v, %q), want (\"\", false, default)", value, ok, source)
	}
}

func TestEmptyNewFallsBackToLegacy(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("NEXUS_HILBERT_EMPTY", "")
	t.Setenv("ONGRID_EMPTY", "old")

	value, ok, source := Lookup("EMPTY")
	if value != "old" || !ok || source != "legacy" {
		t.Fatalf("Lookup = (%q, %v, %q), want (old, true, legacy)", value, ok, source)
	}
}

func TestGetAndOr(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("NEXUS_HILBERT_GET", "value")

	if got := Get("GET"); got != "value" {
		t.Fatalf("Get = %q, want value", got)
	}
	if got := Or("GET", "fallback"); got != "value" {
		t.Fatalf("Or = %q, want value", got)
	}
	if got := Or("MISSING_GET", "fallback"); got != "fallback" {
		t.Fatalf("Or missing = %q, want fallback", got)
	}
}

func TestBoolAndBoolLoose(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("NEXUS_HILBERT_BOOL", "true")
	t.Setenv("NEXUS_HILBERT_LOOSE", "enabled")

	if !Bool("BOOL", false) {
		t.Fatal("Bool = false, want true")
	}
	if !BoolLoose("LOOSE", false) {
		t.Fatal("BoolLoose = false, want true")
	}
	if Bool("INVALID_BOOL", true) != true {
		t.Fatal("Bool invalid fallback = false, want true")
	}
}

func TestIntAndPositiveInt(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("NEXUS_HILBERT_INT", "0")
	t.Setenv("NEXUS_HILBERT_POSITIVE", "7")

	if got := Int("INT", 9); got != 0 {
		t.Fatalf("Int = %d, want 0", got)
	}
	if got := PositiveInt("POSITIVE", 9); got != 7 {
		t.Fatalf("PositiveInt = %d, want 7", got)
	}
	if got := PositiveInt("INT", 9); got != 9 {
		t.Fatalf("PositiveInt zero = %d, want fallback 9", got)
	}
	if got := Int64("INT", 9); got != 0 {
		t.Fatalf("Int64 = %d, want 0", got)
	}
}

func TestLookupValue(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("ONGRID_LOOKUP_VALUE", "legacy")

	value, ok := LookupValue("LOOKUP_VALUE")
	if value != "legacy" || !ok {
		t.Fatalf("LookupValue = (%q, %v), want (legacy, true)", value, ok)
	}
}

func TestFloat(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("NEXUS_HILBERT_FLOAT", "1.25")

	if got := Float("FLOAT", 0); got != 1.25 {
		t.Fatalf("Float = %v, want 1.25", got)
	}
}

func TestDurationAndPositiveDuration(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("NEXUS_HILBERT_DUR", "30")
	t.Setenv("NEXUS_HILBERT_NEG_DUR", "-1s")

	if got := Duration("DUR", time.Second); got != 30*time.Second {
		t.Fatalf("Duration seconds = %v, want 30s", got)
	}
	if got := PositiveDuration("NEG_DUR", time.Second); got != time.Second {
		t.Fatalf("PositiveDuration negative = %v, want fallback", got)
	}
}

func TestCSV(t *testing.T) {
	resetWarningsForTest()
	t.Setenv("NEXUS_HILBERT_CSV", " a, b; c ,, ")

	got := CSV("CSV", []string{"fallback"})
	want := []string{"a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("CSV = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("CSV = %#v, want %#v", got, want)
		}
	}
}

func TestSuffix(t *testing.T) {
	cases := map[string]string{
		"ONGRID_DATA_DIR":        "DATA_DIR",
		"NEXUS_HILBERT_DATA_DIR": "DATA_DIR",
		"DATA_DIR":               "DATA_DIR",
	}
	for in, want := range cases {
		if got := Suffix(in); got != want {
			t.Fatalf("Suffix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLegacyWarningOnce(t *testing.T) {
	resetWarningsForTest()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	t.Setenv("ONGRID_WARN_ONCE", "x")
	_ = Get("WARN_ONCE")
	_ = Get("WARN_ONCE")

	if n := strings.Count(buf.String(), "ONGRID_WARN_ONCE"); n != 1 {
		t.Fatalf("legacy warning count = %d, want 1; log=%q", n, buf.String())
	}
}
