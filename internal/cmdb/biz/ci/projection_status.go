package ci

import (
	"context"
	"fmt"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// MaxProjectionStatusQueries bounds one status lookup batch.
const MaxProjectionStatusQueries = 500

// QueryProjectionStatuses validates a status lookup request and delegates to
// the projection repository.
func (u *Usecase) QueryProjectionStatuses(ctx context.Context, sourceSystem string, items []ProjectionStatusQuery) ([]ProjectionStatus, error) {
	if u.projection == nil {
		return nil, errs.ErrNotWiredYet
	}
	sourceSystem = strings.TrimSpace(sourceSystem)
	if sourceSystem == "" || len(sourceSystem) > 64 {
		return nil, fmt.Errorf("%w: source_system must be 1-64 characters", errs.ErrInvalid)
	}
	if len(items) == 0 || len(items) > MaxProjectionStatusQueries {
		return nil, fmt.Errorf("%w: items must contain 1-%d entries", errs.ErrInvalid, MaxProjectionStatusQueries)
	}
	clean := make([]ProjectionStatusQuery, 0, len(items))
	for _, item := range items {
		entityType := strings.TrimSpace(item.EntityType)
		sourceID := strings.TrimSpace(item.SourceID)
		if entityType == "" || len(entityType) > 32 || sourceID == "" || len(sourceID) > 128 {
			return nil, fmt.Errorf("%w: each status query needs a valid entity_type and source_id", errs.ErrInvalid)
		}
		clean = append(clean, ProjectionStatusQuery{EntityType: entityType, SourceID: sourceID})
	}
	return u.projection.QueryProjectionStatuses(ctx, sourceSystem, clean)
}
