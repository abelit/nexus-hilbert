package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
)

func TestNewCMDBClientGatedOnURL(t *testing.T) {
	signer := auth.NewSigner("test-secret", time.Minute, time.Hour)
	if got := newCMDBClient(&config.Config{}, signer, slog.Default()); got != nil {
		t.Fatal("empty URL must disable CMDB tools")
	}

	cfg := &config.Config{CMDB: config.CMDBConfig{APIURL: "http://nexus-hilbert-cmdb:8082"}}
	if got := newCMDBClient(cfg, signer, slog.Default()); got == nil {
		t.Fatal("configured URL must build a client")
	}
	cfg.CMDB.ServiceReadEnabled = true
	if got := newCMDBClient(cfg, signer, slog.Default()); got == nil {
		t.Fatal("service-read CMDB client must build")
	}
}
