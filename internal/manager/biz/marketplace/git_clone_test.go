package marketplace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeGitScript(t *testing.T, dir string, body string) string {
	t.Helper()
	script := filepath.Join(dir, "fake-git.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestCloneGitRepo_RetriesWithHTTP11AndSucceeds(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	argsFile := filepath.Join(dir, "args")
	t.Setenv("CALLS_FILE", calls)
	t.Setenv("ARGS_FILE", argsFile)
	dest := filepath.Join(dir, "clone-dest")
	script := writeGitScript(t, dir, `
echo x >> "$CALLS_FILE"
echo "$@" >> "$ARGS_FILE"
count=$(wc -l < "$CALLS_FILE")
if [ "$count" -lt 2 ]; then
  echo "fatal: unable to access: GnuTLS recv error (-110): The TLS connection was non-properly terminated." >&2
  exit 128
fi
for last; do :; done
mkdir -p "$last"
printf -- "---\nname: retry_skill\ndescription: d\n---\n\n# Body\n" > "$last/SKILL.md"
exit 0
`)
	oldDelays := gitCloneRetryDelays
	gitCloneRetryDelays = []time.Duration{time.Millisecond}
	t.Cleanup(func() { gitCloneRetryDelays = oldDelays })

	if err := cloneGitRepo(context.Background(), script, "https://github.com/acme/skill.git", dest, ""); err != nil {
		t.Fatalf("cloneGitRepo: %v", err)
	}
	callBytes, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(strings.Split(strings.TrimSpace(string(callBytes)), "\n")); got != 2 {
		t.Fatalf("git calls = %d, want 2", got)
	}
	argBytes, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(argBytes), "http.version=HTTP/1.1") || !strings.Contains(string(argBytes), "clone") || !strings.Contains(string(argBytes), "--depth=1") {
		t.Fatalf("args = %s", string(argBytes))
	}
	if _, err := os.Stat(filepath.Join(dest, "SKILL.md")); err != nil {
		t.Fatalf("clone output missing: %v", err)
	}
}

func TestCloneGitRepo_ContextCancelStopsRetries(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	t.Setenv("CALLS_FILE", calls)
	script := writeGitScript(t, dir, `
echo x >> "$CALLS_FILE"
exec sleep 5
`)
	oldDelays := gitCloneRetryDelays
	gitCloneRetryDelays = []time.Duration{time.Millisecond}
	t.Cleanup(func() { gitCloneRetryDelays = oldDelays })

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for i := 0; i < 100; i++ {
			if _, err := os.Stat(calls); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	start := time.Now()
	if err := cloneGitRepo(ctx, script, "https://github.com/acme/skill.git", filepath.Join(dir, "dest"), ""); err == nil {
		t.Fatal("expected context cancellation error")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("cancellation took too long: %v", time.Since(start))
	}
	callBytes, _ := os.ReadFile(calls)
	if got := len(strings.Split(strings.TrimSpace(string(callBytes)), "\n")); got != 1 {
		t.Fatalf("git calls after cancel = %d, want 1", got)
	}
}
