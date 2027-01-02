package marketplace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestNormalizeSource_SkillsSh(t *testing.T) {
	cases := []struct {
		name    string
		in      Source
		want    Source
		wantErr bool
	}{
		{
			name: "three segment page link",
			in:   Source{Type: SourceTypeGit, URL: "https://skills.sh/anthropics/skills/pdf"},
			want: Source{Type: SourceTypeGit, URL: "https://github.com/anthropics/skills.git", Skill: "pdf"},
		},
		{
			name: "two segment repo link",
			in:   Source{Type: SourceTypeGit, URL: "https://skills.sh/anthropics/skills"},
			want: Source{Type: SourceTypeGit, URL: "https://github.com/anthropics/skills.git"},
		},
		{
			name: "www variant with empty type",
			in:   Source{URL: "https://www.skills.sh/vercel-labs/skills/find-skills/"},
			want: Source{Type: SourceTypeGit, URL: "https://github.com/vercel-labs/skills.git", Skill: "find-skills"},
		},
		{
			name: "query and hash ignored",
			in:   Source{Type: SourceTypeGit, URL: "https://skills.sh/anthropics/skills/pdf?ref=main#readme"},
			want: Source{Type: SourceTypeGit, URL: "https://github.com/anthropics/skills.git", Skill: "pdf"},
		},
		{
			name: "github url unchanged",
			in:   Source{Type: SourceTypeGit, URL: "https://github.com/owner/repo"},
			want: Source{Type: SourceTypeGit, URL: "https://github.com/owner/repo"},
		},
		{
			name: "owner repo shorthand unchanged",
			in:   Source{Type: SourceTypeGit, URL: "owner/repo"},
			want: Source{Type: SourceTypeGit, URL: "owner/repo"},
		},
		{
			name: "local source unchanged",
			in:   Source{Type: SourceTypeLocal, Path: "/tmp/pack"},
			want: Source{Type: SourceTypeLocal, Path: "/tmp/pack"},
		},
		{
			name: "tarball url unchanged",
			in:   Source{Type: SourceTypeTarball, URL: "https://example.com/pack.tar.gz"},
			want: Source{Type: SourceTypeTarball, URL: "https://example.com/pack.tar.gz"},
		},
		{
			name:    "one segment rejected",
			in:      Source{Type: SourceTypeGit, URL: "https://skills.sh/onlyone"},
			wantErr: true,
		},
		{
			name:    "four segments rejected",
			in:      Source{Type: SourceTypeGit, URL: "https://skills.sh/a/b/c/d"},
			wantErr: true,
		},
		{
			name:    "dotdot slug rejected",
			in:      Source{Type: SourceTypeGit, URL: "https://skills.sh/a/b/../evil"},
			wantErr: true,
		},
		{
			name:    "bad slug rejected",
			in:      Source{Type: SourceTypeGit, URL: "https://skills.sh/a/b/Bad!Slug"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeSource(tc.in)
			if tc.wantErr {
				if !errors.Is(err, errs.ErrInvalid) {
					t.Fatalf("NormalizeSource(%+v) error = %v, want ErrInvalid", tc.in, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeSource(%+v) unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeSource(%+v) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func writeSkillFixture(t *testing.T, dir, frontmatterName string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + frontmatterName + "\ndescription: test skill\n---\n\n# Test\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSelectSkillFromClone_CopiesSelectedSkillWithSiblings(t *testing.T) {
	repo := t.TempDir()
	alpha := filepath.Join(repo, "skills", "alpha")
	writeSkillFixture(t, alpha, "alpha")
	if err := os.WriteFile(filepath.Join(alpha, "helper.txt"), []byte("helper"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSkillFixture(t, filepath.Join(repo, "skills", "beta"), "beta")
	stage := t.TempDir()

	got, err := selectSkillFromClone(repo, stage, "alpha")
	if err != nil {
		t.Fatalf("selectSkillFromClone: %v", err)
	}
	want := filepath.Join(stage, "alpha")
	if got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
	for _, rel := range []string{"SKILL.md", "helper.txt"} {
		if _, err := os.Stat(filepath.Join(got, rel)); err != nil {
			t.Fatalf("missing copied file %s: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(stage, "beta")); !os.IsNotExist(err) {
		t.Fatalf("unselected skill beta was copied (err=%v)", err)
	}
}

func TestSelectSkillFromClone_MatchesHyphenUnderscoreEquivalents(t *testing.T) {
	repo := t.TempDir()
	writeSkillFixture(t, filepath.Join(repo, "skills", "my-skill"), "my-skill")
	stage := t.TempDir()

	if _, err := selectSkillFromClone(repo, stage, "my_skill"); err != nil {
		t.Fatalf("hyphen/underscore directory match failed: %v", err)
	}

	repo2 := t.TempDir()
	writeSkillFixture(t, filepath.Join(repo2, "skills", "frontend"), "frontend-design")
	stage2 := t.TempDir()
	if _, err := selectSkillFromClone(repo2, stage2, "frontend_design"); err != nil {
		t.Fatalf("frontmatter normalized-name match failed: %v", err)
	}
}

func TestSelectSkillFromClone_RejectsAmbiguousMissingInvalidAndEscape(t *testing.T) {
	t.Run("ambiguous", func(t *testing.T) {
		repo := t.TempDir()
		writeSkillFixture(t, filepath.Join(repo, "skills", "a"), "shared")
		writeSkillFixture(t, filepath.Join(repo, "skills", "b"), "shared")
		if _, err := selectSkillFromClone(repo, t.TempDir(), "shared"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "ambiguous") {
			t.Fatalf("ambiguous error = %v, want error containing ambiguous", err)
		}
	})

	t.Run("missing", func(t *testing.T) {
		repo := t.TempDir()
		writeSkillFixture(t, filepath.Join(repo, "skills", "a"), "alpha")
		if _, err := selectSkillFromClone(repo, t.TempDir(), "nope"); err == nil {
			t.Fatal("missing skill: expected error")
		}
	})

	t.Run("invalid slug", func(t *testing.T) {
		repo := t.TempDir()
		writeSkillFixture(t, filepath.Join(repo, "skills", "a"), "alpha")
		if _, err := selectSkillFromClone(repo, t.TempDir(), "../evil"); !errors.Is(err, errs.ErrInvalid) {
			t.Fatalf("invalid slug error = %v, want ErrInvalid", err)
		}
	})

	t.Run("symlink escape", func(t *testing.T) {
		outside := t.TempDir()
		writeSkillFixture(t, outside, "escape")
		repo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(repo, "skills"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(repo, "skills", "escape")); err != nil {
			t.Fatal(err)
		}
		if _, err := selectSkillFromClone(repo, t.TempDir(), "escape"); !errors.Is(err, errs.ErrInvalid) {
			t.Fatalf("symlink escape error = %v, want ErrInvalid", err)
		}
	})
}
