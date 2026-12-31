package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	cmdbclient "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/cmdb"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
)

const reportTargetCheckBudget = 4 * time.Second

// cmdbReportTargetChecker re-checks current CMDB read permission for every CI
// frozen into a case report. It uses the interactive caller token from ctx;
// background callers fail closed via the CMDB client's ErrNoCaller path.
type cmdbReportTargetChecker struct {
	client *cmdbclient.Client
}

func (c cmdbReportTargetChecker) CanReadReportTargets(ctx context.Context, _ cases.ReportActor, ciIDs []uint64) (bool, error) {
	if c.client == nil {
		return false, errors.New("report target ACL: CMDB client not configured")
	}
	if len(ciIDs) == 0 {
		return true, nil
	}
	checkCtx, cancel := context.WithTimeout(ctx, reportTargetCheckBudget)
	defer cancel()
	seen := map[uint64]struct{}{}
	for _, id := range ciIDs {
		if id == 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if _, err := c.client.Get(checkCtx, fmt.Sprintf("/instances/%d", id), nil); err != nil {
			var apiErr *cmdbclient.APIError
			if errors.As(err, &apiErr) && (apiErr.Status == 403 || apiErr.Status == 404) {
				return false, nil
			}
			return false, err
		}
	}
	return true, nil
}
