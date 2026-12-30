package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// PromotionRepo is the persistence surface used by M2.5 shadow-to-active
// promotion. It deliberately exposes only head/episode/formal-instance writes
// and never touches notifications, tickets, workflows, or investigations.
type PromotionRepo interface {
	Transaction(ctx context.Context, fn func(context.Context) error) error
	ListSignalHeadsByScope(ctx context.Context, scope string) ([]model.SignalHead, error)
	GetEpisodeByID(ctx context.Context, id uint64) (*model.Episode, error)
	LockSignalHead(ctx context.Context, scope, signalKey string, seed model.SignalHead) (*model.SignalHead, bool, error)
	UpdateSignalHead(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	CreateEpisode(ctx context.Context, ep *model.Episode) error
	UpdateEpisode(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	GetMirrorIncidentByDedupeKey(ctx context.Context, dedupeKey string) (*model.Incident, error)
	CreateMirrorIncident(ctx context.Context, inc *model.Incident) error
	CreateMirrorEvent(ctx context.Context, ev *model.Event) error
	CreateTaskIfAbsent(ctx context.Context, task *model.Task) (bool, error)
}

// PromotionResult summarizes one promotion pass.
type PromotionResult struct {
	HeadsScanned   int `json:"heads_scanned"`
	ActiveRounds   int `json:"active_rounds"`
	WatermarksOnly int `json:"watermarks_only"`
	Incidents      int `json:"incidents"`
	Skipped        int `json:"skipped"`
}

// PromoteShadowToActive copies only verified active rounds and dedup
// watermarks from shadow:<domain> to active:<domain>. Callers must pause the
// source and reconcile before enabling active writes. Historical resolved
// rounds are intentionally not copied and produce no side effects.
func PromoteShadowToActive(ctx context.Context, repo PromotionRepo, domainID string) (*PromotionResult, error) {
	domainID = strings.TrimSpace(domainID)
	if repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if domainID == "" {
		return nil, fmt.Errorf("%w: domain id required", errs.ErrInvalid)
	}
	if domainID != "default" {
		return nil, fmt.Errorf("%w: M2 promotion is restricted to the shared default domain", errs.ErrForbidden)
	}
	shadowScope := model.RunModeShadow + ":" + domainID
	activeScope := model.RunModeActive + ":" + domainID
	result := &PromotionResult{}
	err := repo.Transaction(ctx, func(txCtx context.Context) error {
		heads, err := repo.ListSignalHeadsByScope(txCtx, shadowScope)
		if err != nil {
			return err
		}
		for i := range heads {
			head := heads[i]
			result.HeadsScanned++
			activeHead, created, err := repo.LockSignalHead(txCtx, activeScope, head.SignalKey, model.SignalHead{
				Scope: activeScope, SignalKey: head.SignalKey, OriginID: head.OriginID, ClusterUID: head.ClusterUID,
				LatestStartSec: head.LatestStartSec, LatestStartNsec: head.LatestStartNsec, RowVersion: 1,
			})
			if err != nil {
				return err
			}
			if !created && (activeHead.CurrentEpisodeID != nil || activeHead.LatestStartSec > 0) {
				result.Skipped++
				continue
			}
			var current *model.Episode
			if head.CurrentEpisodeID != nil && *head.CurrentEpisodeID > 0 {
				current, err = repo.GetEpisodeByID(txCtx, *head.CurrentEpisodeID)
				if err != nil && !errors.Is(err, errs.ErrNotFound) {
					return err
				}
			}
			if current == nil || current.State != model.EpisodeStateFiring || !current.FiringSeen {
				result.WatermarksOnly++
				if err := repo.UpdateSignalHead(txCtx, activeHead.ID, activeHead.RowVersion, map[string]any{
					"latest_start_sec":  head.LatestStartSec,
					"latest_start_nsec": head.LatestStartNsec,
				}); err != nil {
					return err
				}
				continue
			}
			copied := *current
			copied.ID = 0
			copied.Scope = activeScope
			copied.InstanceID = nil
			copied.CaseID = nil
			copied.CreatedAt = time.Time{}
			copied.UpdatedAt = time.Time{}
			copied.RowVersion = 1
			if err := repo.CreateEpisode(txCtx, &copied); err != nil {
				return err
			}
			inc, err := repo.GetMirrorIncidentByDedupeKey(txCtx, DedupeKey(copied.SignalKey))
			if err != nil && !errors.Is(err, errs.ErrNotFound) {
				return err
			}
			if inc == nil {
				inc = promotedIncident(&copied)
				if err := repo.CreateMirrorIncident(txCtx, inc); err != nil {
					return err
				}
				result.Incidents++
			}
			if err := repo.UpdateEpisode(txCtx, copied.ID, copied.RowVersion, map[string]any{
				"instance_id": inc.ID,
			}); err != nil {
				return err
			}
			startAt := time.Unix(copied.StartSec, int64(copied.StartNsec)).UTC()
			epID := copied.ID
			snapshot, _ := json.Marshal(map[string]any{
				"source": "promotion", "shadow_episode_id": current.ID, "episode_key": copied.EpisodeKey,
			})
			if err := repo.CreateMirrorEvent(txCtx, &model.Event{
				IncidentID: inc.ID, EpisodeID: &epID,
				EventType: model.EventTypeFiring, StatusAfter: model.StatusOpen,
				Severity: copied.Severity, Title: copied.Title,
				ActorType: model.ActorTypeSystem, SnapshotJSON: string(snapshot), OccurredAt: startAt,
			}); err != nil {
				return err
			}
			if err := repo.UpdateSignalHead(txCtx, activeHead.ID, activeHead.RowVersion, map[string]any{
				"latest_start_sec":   copied.StartSec,
				"latest_start_nsec":  copied.StartNsec,
				"current_episode_id": copied.ID,
				"incident_id":        inc.ID,
			}); err != nil {
				return err
			}
			payload, _ := json.Marshal(map[string]any{"episode_id": copied.ID, "signal_key": copied.SignalKey})
			if _, err := repo.CreateTaskIfAbsent(txCtx, &model.Task{
				Scope: activeScope, Kind: model.TaskKindMirrorResolve,
				OperationKey: "episode:" + copied.EpisodeKey, PayloadJSON: string(payload),
				State: model.TaskStatePending, NotBefore: startAt,
			}); err != nil {
				return err
			}
			result.ActiveRounds++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func promotedIncident(ep *model.Episode) *model.Incident {
	firedAt := time.Unix(ep.StartSec, int64(ep.StartNsec)).UTC()
	return &model.Incident{
		Title: ep.Title, Scope: model.RuleScopeGlobal, ScopeType: model.RuleScopeGlobal,
		Rule: mirrorRuleKey(ep.RuleName), RuleName: mirrorRuleName(ep.DisplayName, ep.RuleName),
		Severity: ep.Severity, Status: model.StatusOpen, Summary: ep.Summary, Description: ep.Description,
		DedupeKey: DedupeKey(ep.SignalKey), LabelsJSON: "{}", AnnotationsJSON: "{}",
		RunbookURL: ep.RunbookURL, EventCount: 1, FirstFiredAt: firedAt, LastFiredAt: firedAt,
		SourceType: model.IncidentSourceMirror,
	}
}
