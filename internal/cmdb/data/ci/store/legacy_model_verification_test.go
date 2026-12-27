package store

import (
	"context"
	"testing"

	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestVerifyLegacyModelMigrationCompleteReturnsNilWhenAlreadyRetired(t *testing.T) {
	db := newTestDB(t)
	if err := db.AutoMigrate(&citypemodel.CIType{}); err != nil {
		t.Fatalf("migrate model table: %v", err)
	}
	if err := VerifyLegacyModelMigrationComplete(context.Background(), db); err != nil {
		t.Fatalf("verify with no legacy models: %v", err)
	}
}
