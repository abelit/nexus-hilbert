package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	pkgpromquery "github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

// promRecoveryQueryRunner adapts the Manager Prometheus client to the
// recovery collector's scalar query seam. Multi-series results are rejected as
// ambiguous instead of silently selecting one sample.
type promRecoveryQueryRunner struct {
	client *pkgpromquery.Client
}

func (r promRecoveryQueryRunner) QueryScalar(ctx context.Context, expr string, at time.Time) (float64, bool, error) {
	if r.client == nil {
		return 0, false, errors.New("recovery prometheus query: client not configured")
	}
	res, err := r.client.Query(ctx, expr, at)
	if err != nil {
		return 0, false, err
	}
	return recoveryInstantScalar(res)
}

func recoveryInstantScalar(res *pkgpromquery.InstantResult) (float64, bool, error) {
	if res == nil {
		return 0, false, nil
	}
	switch res.ResultType {
	case "scalar":
		var sample [2]any
		if err := json.Unmarshal(res.Result, &sample); err != nil {
			return 0, false, fmt.Errorf("recovery prometheus query: decode scalar: %w", err)
		}
		return promSampleFloat(sample[1])
	case "vector":
		var rows []struct {
			Value [2]any `json:"value"`
		}
		if err := json.Unmarshal(res.Result, &rows); err != nil {
			return 0, false, fmt.Errorf("recovery prometheus query: decode vector: %w", err)
		}
		if len(rows) == 0 {
			return 0, false, nil
		}
		if len(rows) > 1 {
			return 0, false, fmt.Errorf("recovery prometheus query: ambiguous vector with %d series", len(rows))
		}
		return promSampleFloat(rows[0].Value[1])
	case "string":
		return 0, false, nil
	default:
		return 0, false, fmt.Errorf("recovery prometheus query: unsupported result type %q", res.ResultType)
	}
}

func promSampleFloat(v any) (float64, bool, error) {
	switch n := v.(type) {
	case string:
		f, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return 0, false, fmt.Errorf("recovery prometheus query: invalid numeric sample: %w", err)
		}
		return f, true, nil
	case float64:
		return n, true, nil
	default:
		return 0, false, fmt.Errorf("recovery prometheus query: invalid sample type %T", v)
	}
}

var _ cases.RecoveryQueryRunner = promRecoveryQueryRunner{}
