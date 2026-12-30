package alert

import "time"

// InvestigationBudgetLock is a single seed row used to serialize atomic
// concurrency checks across Manager replicas.
type InvestigationBudgetLock struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Name      string    `gorm:"column:name;size:32;not null;uniqueIndex"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (InvestigationBudgetLock) TableName() string { return "alert_investigation_budget_locks" }

// InvestigationSlot is one lease-held slot in the shared investigation
// concurrency budget. SlotKey is unique so duplicate requests cannot consume
// two slots.
type InvestigationSlot struct {
	ID         uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	SlotKey    string    `gorm:"column:slot_key;size:128;not null;uniqueIndex"`
	Kind       string    `gorm:"column:kind;size:32;not null;default:''"`
	LeaseOwner string    `gorm:"column:lease_owner;size:128;not null;default:''"`
	LeaseUntil time.Time `gorm:"column:lease_until;not null;index:idx_alert_investigation_slots_lease_until"`
	CreatedAt  time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt  time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (InvestigationSlot) TableName() string { return "alert_investigation_slots" }
