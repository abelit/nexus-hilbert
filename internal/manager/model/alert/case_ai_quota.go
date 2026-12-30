package alert

import "time"

// CaseAIQuota tracks the daily case AI report quota per scope. The unique
// row is locked during reservation so replicas cannot oversubscribe it.
type CaseAIQuota struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope     string    `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_case_ai_quota_scope_kind_day,priority:1"`
	Kind      string    `gorm:"column:kind;size:32;not null;uniqueIndex:uk_alert_case_ai_quota_scope_kind_day,priority:2"`
	Day       string    `gorm:"column:day;size:10;not null;uniqueIndex:uk_alert_case_ai_quota_scope_kind_day,priority:3"`
	Used      int       `gorm:"column:used;not null;default:0"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (CaseAIQuota) TableName() string { return "alert_case_ai_quotas" }
