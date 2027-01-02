package aiops

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/approval"
	managerbizmarketplace "github.com/abelit/nexus-hilbert/internal/manager/biz/marketplace"
	approvalstore "github.com/abelit/nexus-hilbert/internal/manager/data/approval/store"
	marketplacestore "github.com/abelit/nexus-hilbert/internal/manager/data/marketplace/store"
)

func TestInstallSkillApproval_DetachedExecutionSurvivesRequestCancel(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "install-skill.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := approvalstore.Migrate(db); err != nil {
		t.Fatal(err)
	}
	marketRepo := marketplacestore.NewRepo(db)
	if err := marketplacestore.Migrate(db); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	root := filepath.Join(dir, "skills")
	started := filepath.Join(dir, "git-started")
	script := filepath.Join(dir, "fake-git.sh")
	body := "#!/bin/sh\n" +
		"touch " + started + "\n" +
		"sleep 0.5\n" +
		"for last; do :; done\n" +
		"mkdir -p \"$last\"\n" +
		"printf -- '---\\nname: remote_skill\\ndescription: d\\n---\\n\\n# Body\\n' > \"$last/SKILL.md\"\n" +
		"exit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	mpUC := managerbizmarketplace.NewUsecase(marketRepo, nil, nil, managerbizmarketplace.Config{
		SystemSkillsRoot: root,
		StagingDir:       filepath.Join(dir, "staging"),
		AllowedSources:   []string{"git", "local"},
		DevMode:          true,
		GitCmd:           script,
	}, nil)
	uc := approval.NewUsecase(approvalstore.NewRepo(db), nil)
	uc.RequireAuthorization(approval.AuthorizerFunc(func(context.Context, uint64) error { return nil }))
	ApprovalExecutors{Marketplace: mpUC}.Register(uc)

	id, err := InstallSkillProposer{Usecase: uc}.ProposeInstall(context.Background(), "https://github.com/acme/skill.git", "git", "", "sess-install", 42)
	if err != nil {
		t.Fatalf("ProposeInstall: %v", err)
	}
	proposed, err := uc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(proposed.PayloadJSON), &payload); err != nil {
		t.Fatal(err)
	}
	if cmd, _ := payload["command"].(string); !strings.Contains(cmd, "https://github.com/acme/skill.git") {
		t.Fatalf("payload command = %v", payload["command"])
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	var approveStatus string
	var approveErr error
	go func() {
		defer close(done)
		a, err := uc.Approve(ctx, 1, id)
		approveErr = err
		if a != nil {
			approveStatus = a.Status
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("git clone was not started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if approveErr != nil {
		t.Fatalf("Approve: %v", approveErr)
	}
	if approveStatus != "executed" {
		t.Fatalf("approval status = %q, want executed", approveStatus)
	}
	if _, err := os.Stat(filepath.Join(root, "skill", "SKILL.md")); err != nil {
		t.Fatalf("installed skill missing: %v", err)
	}
}
