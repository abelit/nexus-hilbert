package authstore

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/abelit/nexus-hilbert/internal/iam/model"
)

// Migrate registers the login-security tables with AutoMigrate. It is
// dialect-agnostic and composed by cmd/nexus-hilbert's migration list.
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(
		&model.CaptchaChallenge{},
		&model.CaptchaTicket{},
		&model.LoginFailure{},
		&model.LoginLockout{},
		&model.ChallengeRate{},
		&model.UserTOTP{},
		&model.TOTPRecoveryCode{},
		&model.TOTPSession{},
	)
}

// CleanupOnce deletes expired state and long-consumed challenges/tickets.
// Rows are also treated as absent when read past their expiry; this sweep
// keeps the tables bounded.
func CleanupOnce(ctx context.Context, db *gorm.DB, now time.Time) error {
	stale := now.Add(-time.Hour)
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("expires_at < ? OR (consumed_at IS NOT NULL AND consumed_at < ?)", now, stale).
			Delete(&model.CaptchaChallenge{}).Error; err != nil {
			return err
		}
		if err := tx.Where("expires_at < ? OR (consumed_at IS NOT NULL AND consumed_at < ?)", now, stale).
			Delete(&model.CaptchaTicket{}).Error; err != nil {
			return err
		}
		if err := tx.Where("expires_at < ?", now).Delete(&model.LoginFailure{}).Error; err != nil {
			return err
		}
		if err := tx.Where("expires_at < ?", now).Delete(&model.LoginLockout{}).Error; err != nil {
			return err
		}
		if err := tx.Where("expires_at < ?", now).Delete(&model.ChallengeRate{}).Error; err != nil {
			return err
		}
		if err := tx.Where("expires_at < ?", now).Delete(&model.TOTPSession{}).Error; err != nil {
			return err
		}
		return nil
	})
}

// Cleanup runs CleanupOnce immediately and then every interval until ctx is
// cancelled. Callers start it from cmd and pass the root context so shutdown
// stops the goroutine.
func Cleanup(ctx context.Context, db *gorm.DB, interval time.Duration, log func(err error)) {
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	run := func() {
		if err := CleanupOnce(ctx, db, time.Now()); err != nil && log != nil {
			log(err)
		}
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
