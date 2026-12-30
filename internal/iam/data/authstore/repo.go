// Package authstore is the GORM-backed persistence for login security state:
// captcha challenges/tickets, failed-attempt counters and lockouts, challenge
// issuance limits, TOTP bindings/recovery codes and pending sessions.
//
// It is shared by iam/biz/captcha and iam/biz/totp. Both dialects (SQLite and
// MySQL) are supported through dialect-agnostic GORM expressions only.
package authstore

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/captcha"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Repo implements the captcha and totp persistence contracts.
type Repo struct {
	db *gorm.DB
}

// NewRepo builds the repository around an opened *gorm.DB.
func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

// FailureDimension is the guard's dimension type; aliasing keeps the data
// layer's method set identical to the biz Repo interface.
type FailureDimension = captcha.FailureDimension

// ---- captcha challenges / tickets ----

func (r *Repo) CreateChallenge(ctx context.Context, c *model.CaptchaChallenge) error {
	return dbx.WithContext(ctx, r.db).Create(c).Error
}

func (r *Repo) GetChallenge(ctx context.Context, token string) (*model.CaptchaChallenge, error) {
	var row model.CaptchaChallenge
	if err := dbx.WithContext(ctx, r.db).Where("token = ?", token).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

// ConsumeChallenge atomically marks the challenge consumed. It returns false
// when the token is unknown, already consumed, or expired.
func (r *Repo) ConsumeChallenge(ctx context.Context, token string, now time.Time) (bool, error) {
	res := dbx.WithContext(ctx, r.db).Model(&model.CaptchaChallenge{}).
		Where("token = ? AND consumed_at IS NULL AND expires_at > ?", token, now).
		Update("consumed_at", now)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *Repo) CreateTicket(ctx context.Context, t *model.CaptchaTicket) error {
	return dbx.WithContext(ctx, r.db).Create(t).Error
}

// ConsumeTicket atomically consumes a pass ticket bound to ip.
func (r *Repo) ConsumeTicket(ctx context.Context, ticket, ip string, now time.Time) (bool, error) {
	res := dbx.WithContext(ctx, r.db).Model(&model.CaptchaTicket{}).
		Where("ticket = ? AND ip = ? AND consumed_at IS NULL AND expires_at > ?", ticket, ip, now).
		Update("consumed_at", now)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// ---- failed-attempt guard ----

// IsLocked reports whether key has an unexpired lockout.
func (r *Repo) IsLocked(ctx context.Context, key string, now time.Time) (bool, error) {
	var n int64
	err := dbx.WithContext(ctx, r.db).Model(&model.LoginLockout{}).
		Where("`key` = ? AND expires_at > ?", key, now).
		Count(&n).Error
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// RecordFailure increments every dimension's rolling-window counter and writes
// a lockout row (absolute TTL, never extended) for dimensions that reach their
// threshold.
func (r *Repo) RecordFailure(ctx context.Context, now time.Time, window time.Duration, dims []FailureDimension) error {
	if len(dims) == 0 {
		return nil
	}
	return dbx.Transaction(ctx, r.db, func(txCtx context.Context) error {
		db := dbx.WithContext(txCtx, r.db)
		for _, d := range dims {
			if d.Key == "" || d.Threshold < 1 {
				continue
			}
			// Drop an expired counter so the next write starts a new window.
			if err := db.Where("`key` = ? AND expires_at <= ?", d.Key, now).
				Delete(&model.LoginFailure{}).Error; err != nil {
				return err
			}
			res := db.Model(&model.LoginFailure{}).
				Where("`key` = ? AND expires_at > ?", d.Key, now).
				Updates(map[string]any{
					"count":      gorm.Expr("count + 1"),
					"expires_at": now.Add(window),
					"updated_at": now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				row := model.LoginFailure{
					Key:       d.Key,
					Count:     1,
					ExpiresAt: now.Add(window),
				}
				if err := db.Create(&row).Error; err != nil {
					return err
				}
			}
			var current model.LoginFailure
			if err := db.Select("count").Where("`key` = ?", d.Key).First(&current).Error; err != nil {
				return err
			}
			if current.Count >= d.Threshold {
				// Replace an expired lockout, keep an active one untouched so
				// later failures never extend its absolute TTL.
				if err := db.Where("`key` = ? AND expires_at <= ?", d.Key, now).
					Delete(&model.LoginLockout{}).Error; err != nil {
					return err
				}
				lock := model.LoginLockout{Key: d.Key, ExpiresAt: now.Add(d.LockoutTTL)}
				if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&lock).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// GetFailureCount returns the current count for key, or 0 when the row is
// missing or its window has expired.
func (r *Repo) GetFailureCount(ctx context.Context, key string, now time.Time) (int, error) {
	var row model.LoginFailure
	if err := dbx.WithContext(ctx, r.db).Where("`key` = ?", key).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	if !now.Before(row.ExpiresAt) {
		return 0, nil
	}
	return row.Count, nil
}

// ClearFailure removes one dimension's failure counter.
func (r *Repo) ClearFailure(ctx context.Context, key string) error {
	return dbx.WithContext(ctx, r.db).Where("`key` = ?", key).Delete(&model.LoginFailure{}).Error
}

// Unlock deletes lockout and failure rows matching an exact key or a LIKE
// pattern. Patterns are built by the caller from validated hex hashes and IP
// literals, so they contain no LIKE metacharacters.
func (r *Repo) Unlock(ctx context.Context, exactKeys, likePatterns []string) (int64, error) {
	if len(exactKeys) == 0 && len(likePatterns) == 0 {
		return 0, nil
	}
	var deleted int64
	err := dbx.Transaction(ctx, r.db, func(txCtx context.Context) error {
		db := dbx.WithContext(txCtx, r.db)
		for _, tbl := range []any{&model.LoginLockout{}, &model.LoginFailure{}} {
			q := db.Where("1 = 0")
			for _, k := range exactKeys {
				q = q.Or("`key` = ?", k)
			}
			for _, p := range likePatterns {
				q = q.Or("`key` LIKE ?", p)
			}
			res := q.Delete(tbl)
			if res.Error != nil {
				return res.Error
			}
			if _, ok := tbl.(*model.LoginLockout); ok {
				deleted += res.RowsAffected
			}
		}
		return nil
	})
	return deleted, err
}

// CheckAndIncrementChallengeRate applies a fixed-window per-IP issuance quota.
// It returns allowed=false once the window's count would exceed limit; the
// window starts on the first call and is never extended by later calls.
func (r *Repo) CheckAndIncrementChallengeRate(ctx context.Context, ip string, limit int, window time.Duration, now time.Time) (bool, error) {
	if limit < 1 {
		return true, nil
	}
	allowed := true
	err := dbx.Transaction(ctx, r.db, func(txCtx context.Context) error {
		db := dbx.WithContext(txCtx, r.db)
		var row model.ChallengeRate
		err := db.Where("ip = ?", ip).First(&row).Error
		switch {
		case err == nil && now.Before(row.ExpiresAt):
			row.Count++
			if err := db.Model(&model.ChallengeRate{}).Where("id = ?", row.ID).Update("count", row.Count).Error; err != nil {
				return err
			}
			if row.Count > limit {
				allowed = false
			}
			return nil
		case err == nil || errors.Is(err, gorm.ErrRecordNotFound):
			if err == nil {
				if err := db.Where("id = ?", row.ID).Delete(&model.ChallengeRate{}).Error; err != nil {
					return err
				}
			}
			fresh := model.ChallengeRate{IP: ip, Count: 1, ExpiresAt: now.Add(window)}
			return db.Create(&fresh).Error
		default:
			return err
		}
	})
	if err != nil {
		return false, err
	}
	return allowed, nil
}

// ---- TOTP binding / recovery codes ----

func (r *Repo) GetUserTOTP(ctx context.Context, userID uint64) (*model.UserTOTP, error) {
	var row model.UserTOTP
	if err := dbx.WithContext(ctx, r.db).Where("user_id = ?", userID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

func (r *Repo) UpsertUserTOTP(ctx context.Context, row *model.UserTOTP) error {
	return dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"secret_enc", "enabled_at", "last_used_step", "updated_at"}),
	}).Create(row).Error
}

// UpdateLastUsedStep records an accepted time step only if it is strictly
// newer than the stored one, preventing replay of an accepted code.
func (r *Repo) UpdateLastUsedStep(ctx context.Context, userID uint64, step int64) (bool, error) {
	res := dbx.WithContext(ctx, r.db).Model(&model.UserTOTP{}).
		Where("user_id = ? AND last_used_step < ?", userID, step).
		Update("last_used_step", step)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// ReplaceRecoveryCodes revokes all old codes and inserts fresh hashes.
func (r *Repo) ReplaceRecoveryCodes(ctx context.Context, userID uint64, hashes []string) error {
	return dbx.Transaction(ctx, r.db, func(txCtx context.Context) error {
		db := dbx.WithContext(txCtx, r.db)
		if err := db.Where("user_id = ?", userID).Delete(&model.TOTPRecoveryCode{}).Error; err != nil {
			return err
		}
		for _, h := range hashes {
			row := model.TOTPRecoveryCode{UserID: userID, CodeHash: h}
			if err := db.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *Repo) ListUnusedRecoveryCodes(ctx context.Context, userID uint64) ([]model.TOTPRecoveryCode, error) {
	var rows []model.TOTPRecoveryCode
	err := dbx.WithContext(ctx, r.db).
		Where("user_id = ? AND used_at IS NULL", userID).
		Order("id asc").Find(&rows).Error
	return rows, err
}

// ConsumeRecoveryCode marks one unused code consumed atomically.
func (r *Repo) ConsumeRecoveryCode(ctx context.Context, id uint64, now time.Time) (bool, error) {
	res := dbx.WithContext(ctx, r.db).Model(&model.TOTPRecoveryCode{}).
		Where("id = ? AND used_at IS NULL", id).Update("used_at", now)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *Repo) CountUnusedRecoveryCodes(ctx context.Context, userID uint64) (int64, error) {
	var n int64
	err := dbx.WithContext(ctx, r.db).Model(&model.TOTPRecoveryCode{}).
		Where("user_id = ? AND used_at IS NULL", userID).Count(&n).Error
	return n, err
}

// DeleteUserTOTP removes the binding, every recovery code and all pending
// sessions for the user.
func (r *Repo) DeleteUserTOTP(ctx context.Context, userID uint64) error {
	return dbx.Transaction(ctx, r.db, func(txCtx context.Context) error {
		db := dbx.WithContext(txCtx, r.db)
		if err := db.Where("user_id = ?", userID).Delete(&model.UserTOTP{}).Error; err != nil {
			return err
		}
		if err := db.Where("user_id = ?", userID).Delete(&model.TOTPRecoveryCode{}).Error; err != nil {
			return err
		}
		return db.Where("user_id = ?", userID).Delete(&model.TOTPSession{}).Error
	})
}

// ---- TOTP pending sessions ----

func (r *Repo) CreateSession(ctx context.Context, s *model.TOTPSession) error {
	return dbx.WithContext(ctx, r.db).Create(s).Error
}

func (r *Repo) GetSession(ctx context.Context, ticket string) (*model.TOTPSession, error) {
	var row model.TOTPSession
	if err := dbx.WithContext(ctx, r.db).Where("ticket = ?", ticket).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

// IncrementSessionTries bumps the per-ticket attempt counter and returns the
// new value.
func (r *Repo) IncrementSessionTries(ctx context.Context, ticket string) (int, error) {
	var tries int
	err := dbx.Transaction(ctx, r.db, func(txCtx context.Context) error {
		db := dbx.WithContext(txCtx, r.db)
		if err := db.Model(&model.TOTPSession{}).Where("ticket = ?", ticket).
			Update("tries", gorm.Expr("tries + 1")).Error; err != nil {
			return err
		}
		var row model.TOTPSession
		if err := db.Select("tries").Where("ticket = ?", ticket).First(&row).Error; err != nil {
			return err
		}
		tries = row.Tries
		return nil
	})
	return tries, err
}

func (r *Repo) UpdateSessionCandidate(ctx context.Context, ticket, enc string) error {
	return dbx.WithContext(ctx, r.db).Model(&model.TOTPSession{}).
		Where("ticket = ?", ticket).Update("candidate_secret_enc", enc).Error
}

func (r *Repo) DeleteSession(ctx context.Context, ticket string) error {
	return dbx.WithContext(ctx, r.db).Where("ticket = ?", ticket).Delete(&model.TOTPSession{}).Error
}

// DeleteUserSessions removes a user's sessions, optionally limited to one
// purpose ("" deletes all).
func (r *Repo) DeleteUserSessions(ctx context.Context, userID uint64, purpose string) error {
	q := dbx.WithContext(ctx, r.db).Where("user_id = ?", userID)
	if purpose != "" {
		q = q.Where("purpose = ?", purpose)
	}
	return q.Delete(&model.TOTPSession{}).Error
}
