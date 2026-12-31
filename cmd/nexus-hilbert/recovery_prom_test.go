package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	pkgpromquery "github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

func TestRecoveryInstantScalarSupportsScalarAndSingleVector(t *testing.T) {
	value, found, err := recoveryInstantScalar(&pkgpromquery.InstantResult{
		ResultType: "scalar", Result: json.RawMessage(`[1710000000,"0.99"]`),
	})
	require.NoError(t, err)
	require.True(t, found)
	require.InDelta(t, 0.99, value, 1e-9)

	value, found, err = recoveryInstantScalar(&pkgpromquery.InstantResult{
		ResultType: "vector", Result: json.RawMessage(`[{"metric":{"service":"orders"},"value":[1710000000,"0.01"]}]`),
	})
	require.NoError(t, err)
	require.True(t, found)
	require.InDelta(t, 0.01, value, 1e-9)

	value, found, err = recoveryInstantScalar(&pkgpromquery.InstantResult{
		ResultType: "vector", Result: json.RawMessage(`[]`),
	})
	require.NoError(t, err)
	require.False(t, found)
	require.Zero(t, value)

	_, found, err = recoveryInstantScalar(&pkgpromquery.InstantResult{
		ResultType: "vector", Result: json.RawMessage(`[{"value":[1,"1"]},{"value":[1,"0"]}]`),
	})
	require.Error(t, err, "multi-series vector must be rejected as ambiguous")
	require.False(t, found)

	_, _, err = recoveryInstantScalar(&pkgpromquery.InstantResult{
		ResultType: "matrix", Result: json.RawMessage(`[]`),
	})
	require.Error(t, err)
}
