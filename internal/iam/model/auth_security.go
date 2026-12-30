package model

import "time"

// Login security persistence owned by the iam BC. These tables back the
// slider captcha, failed-attempt lockout and TOTP second factor. All state is
// stored in the same relational database as users (SQLite or MySQL) so
// pending tickets survive restarts and are shared across manager instances.

// CaptchaChallenge is one issued slider puzzle. Image bytes are rendered from
// these parameters on demand and never stored; NeedOffset is derived from
// GapX - PieceX0 and is never sent to a client.
type CaptchaChallenge struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	Token      string    `gorm:"size:32;uniqueIndex;not null"`
	IP         string    `gorm:"size:64;not null;default:''"`
	Seed       int64     `gorm:"not null;default:0"`
	GapX       int       `gorm:"not null"`
	GapY       int       `gorm:"not null"`
	PieceX0    int       `gorm:"not null"`
	PieceSize  int       `gorm:"not null"`
	Width      int       `gorm:"not null"`
	Height     int       `gorm:"not null"`
	ExpiresAt  time.Time `gorm:"index;not null"`
	ConsumedAt *time.Time
	CreatedAt  time.Time
}

func (CaptchaChallenge) TableName() string { return "auth_captcha_challenges" }

// CaptchaTicket is a one-time, source-bound pass ticket issued after the
// puzzle is solved and consumed by the login endpoint.
type CaptchaTicket struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	Ticket     string    `gorm:"size:32;uniqueIndex;not null"`
	IP         string    `gorm:"size:64;not null;default:''"`
	ExpiresAt  time.Time `gorm:"index;not null"`
	ConsumedAt *time.Time
	CreatedAt  time.Time
}

func (CaptchaTicket) TableName() string { return "auth_captcha_tickets" }

// LoginFailure is a rolling-window failed-attempt counter for one dimension
// key (pair:<ip>:<email hash>, ip:<ip>, user:<email hash>).
type LoginFailure struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement"`
	Key       string    `gorm:"size:160;uniqueIndex;not null"`
	Count     int       `gorm:"not null;default:0"`
	ExpiresAt time.Time `gorm:"index;not null"`
	UpdatedAt time.Time
}

func (LoginFailure) TableName() string { return "auth_login_failures" }

// LoginLockout marks a dimension key as locked until ExpiresAt. Rows are
// created with an absolute TTL and never extended by later failures.
type LoginLockout struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement"`
	Key       string    `gorm:"size:160;uniqueIndex;not null"`
	ExpiresAt time.Time `gorm:"index;not null"`
	CreatedAt time.Time
}

func (LoginLockout) TableName() string { return "auth_login_lockouts" }

// ChallengeRate is a fixed-window per-IP issuance quota for captcha
// challenges, protecting the image renderer from abuse.
type ChallengeRate struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement"`
	IP        string    `gorm:"size:64;uniqueIndex;not null"`
	Count     int       `gorm:"not null;default:0"`
	ExpiresAt time.Time `gorm:"index;not null"`
}

func (ChallengeRate) TableName() string { return "auth_challenge_rates" }

// UserTOTP holds one user's TOTP binding. SecretEnc is AES-256-GCM ciphertext;
// LastUsedStep guards against replaying an accepted time step.
type UserTOTP struct {
	UserID       uint64 `gorm:"primaryKey;autoIncrement:false"`
	SecretEnc    string `gorm:"type:text;not null"`
	EnabledAt    time.Time
	LastUsedStep int64 `gorm:"not null;default:0"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (UserTOTP) TableName() string { return "auth_user_totp" }

// TOTPRecoveryCode is one single-use recovery code (argon2id hash).
type TOTPRecoveryCode struct {
	ID        uint64 `gorm:"primaryKey;autoIncrement"`
	UserID    uint64 `gorm:"index;not null"`
	CodeHash  string `gorm:"size:255;not null"`
	UsedAt    *time.Time
	CreatedAt time.Time
}

func (TOTPRecoveryCode) TableName() string { return "auth_totp_recovery_codes" }

// TOTPSession is a short-lived pending-ticket state: either a login that
// passed the password but still owes a second factor (purpose "verify"), an
// enrollment required during login, or a self-service enrollment ("enroll").
type TOTPSession struct {
	ID                 uint64    `gorm:"primaryKey;autoIncrement"`
	Ticket             string    `gorm:"size:32;uniqueIndex;not null"`
	UserID             uint64    `gorm:"index;not null"`
	IP                 string    `gorm:"size:64;not null;default:''"`
	TenantID           string    `gorm:"size:64;not null;default:''"`
	Purpose            string    `gorm:"size:16;not null"`
	Flow               string    `gorm:"size:16;not null"`
	Tries              int       `gorm:"not null;default:0"`
	ExpiresAt          time.Time `gorm:"index;not null"`
	CandidateSecretEnc string    `gorm:"type:text;not null;default:''"`
	CreatedAt          time.Time
}

func (TOTPSession) TableName() string { return "auth_totp_sessions" }
