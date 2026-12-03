package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.go")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readTemp(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRewriteFileGetenvRemovesOSImport(t *testing.T) {
	path := writeTemp(t, `package sample

import "os"

func f() string {
	return os.Getenv("ONGRID_FOO")
}
`)

	changed, err := RewriteFile(path, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("RewriteFile reported no change")
	}

	out := readTemp(t, path)
	if !strings.Contains(out, `envcompat.Get("FOO")`) {
		t.Fatalf("missing envcompat.Get rewrite:\n%s", out)
	}
	if strings.Contains(out, `"os"`) {
		t.Fatalf("os import was not removed:\n%s", out)
	}
	if !strings.Contains(out, `"example.com/mod/internal/pkg/envcompat"`) {
		t.Fatalf("missing envcompat import:\n%s", out)
	}
}

func TestRewriteFileLookupEnvKeepsOSImport(t *testing.T) {
	path := writeTemp(t, `package sample

import (
	"os"
)

func f() (string, bool) {
	_, _ = os.Stat("x")
	v, ok := os.LookupEnv("ONGRID_BAR")
	return v, ok
}
`)

	changed, err := RewriteFile(path, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("RewriteFile reported no change")
	}

	out := readTemp(t, path)
	if !strings.Contains(out, `envcompat.LookupValue("BAR")`) {
		t.Fatalf("missing envcompat.LookupValue rewrite:\n%s", out)
	}
	if !strings.Contains(out, `"os"`) {
		t.Fatalf("os import was removed although os.Stat remains:\n%s", out)
	}
}

func TestRewriteFileIgnoresOSSubstringInComments(t *testing.T) {
	path := writeTemp(t, `package sample

import "os"

// Repos. must not keep the os import alive.
func f() string {
	return os.Getenv("ONGRID_FOO")
}
`)

	changed, err := RewriteFile(path, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("RewriteFile reported no change")
	}

	out := readTemp(t, path)
	if strings.Contains(out, `"os"`) {
		t.Fatalf("os import was kept by a comment substring:\n%s", out)
	}
}

func TestRewriteFileIgnoresOSMentionInComment(t *testing.T) {
	path := writeTemp(t, `package sample

import "os"

// The caller used os.Getenv before this migration.
func f() string {
	return os.Getenv("ONGRID_FOO")
}
`)

	changed, err := RewriteFile(path, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("RewriteFile reported no change")
	}

	out := readTemp(t, path)
	if strings.Contains(out, `"os"`) {
		t.Fatalf("os import was kept by an os.Getenv comment:\n%s", out)
	}
}

func TestCleanUnusedOSImport(t *testing.T) {
	path := writeTemp(t, `package sample

import (
	"os"
)

// os.Getenv is only mentioned in a comment.
func f() string { return "ok" }
`)

	changed, err := CleanUnusedOSImport(path)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("CleanUnusedOSImport reported no change")
	}
	if out := readTemp(t, path); strings.Contains(out, `"os"`) {
		t.Fatalf("os import was not removed:\n%s", out)
	}

	used := writeTemp(t, `package sample

import "os"

func f() { _, _ = os.Stat("x") }
`)
	changed, err = CleanUnusedOSImport(used)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("CleanUnusedOSImport removed a used os import")
	}
}

func TestRewriteFileNoMatch(t *testing.T) {
	path := writeTemp(t, `package sample

func f() string { return "ok" }
`)

	changed, err := RewriteFile(path, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("RewriteFile changed a file with no legacy reads")
	}
}
