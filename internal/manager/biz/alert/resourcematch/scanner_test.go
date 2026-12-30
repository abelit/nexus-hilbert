package resourcematch

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	infrasyncbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

type fakeRepo struct {
	state   *model.ProcessingState
	eps     []model.Episode
	inc     map[uint64]*model.Incident
	matches []model.ResourceMatch
}

func (r *fakeRepo) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func (r *fakeRepo) LockProcessingState(_ context.Context, scope, kind, partition string, seed model.ProcessingState) (*model.ProcessingState, bool, error) {
	if r.state == nil {
		seed.Scope, seed.Kind, seed.PartitionKey = scope, kind, partition
		if seed.PayloadJSON == "" {
			seed.PayloadJSON = "{}"
		}
		seed.RowVersion = 1
		r.state = &seed
		return r.state, true, nil
	}
	return r.state, false, nil
}

func (r *fakeRepo) UpdateProcessingState(_ context.Context, _ uint64, _ uint64, fields map[string]any) error {
	if r.state != nil {
		if p, ok := fields["payload_json"].(string); ok {
			r.state.PayloadJSON = p
		}
		r.state.RowVersion++
	}
	return nil
}

func (r *fakeRepo) ListEpisodesForResourceResolve(_ context.Context, afterID uint64, limit int) ([]model.Episode, error) {
	var out []model.Episode
	for _, ep := range r.eps {
		if ep.ID > afterID {
			out = append(out, ep)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func (r *fakeRepo) GetIncidentForIngest(_ context.Context, id uint64) (*model.Incident, error) {
	if inc, ok := r.inc[id]; ok {
		return inc, nil
	}
	return nil, nil
}

func (r *fakeRepo) UpsertResourceMatches(_ context.Context, matches []model.ResourceMatch) error {
	r.matches = append(r.matches, matches...)
	return nil
}

type fakeResolver struct {
	items []IdentityItem
	out   []IdentityResult
	err   error
}

func (r *fakeResolver) ResolveManagerIdentities(_ context.Context, items []IdentityItem) ([]IdentityResult, error) {
	r.items = append(r.items, items...)
	return r.out, r.err
}

func TestScannerResolvesTrustedIdentitiesAndKeepsWeakLabelsAsCandidates(t *testing.T) {
	ctx := context.Background()
	devID := uint64(7)
	inc := &model.Incident{
		ID: 11, DeviceID: &devID,
		LabelsJSON: `{"node_uid":"node-a","service":"pay","ip":"10.0.0.1","hostname":"db-01"}`,
	}
	ep := model.Episode{
		ID: 3, Scope: "active:default", ClusterUID: "cluster-a",
		InstanceID: &inc.ID, StartSec: 100,
	}
	ciCluster := uint64(42)
	ciDevice := uint64(99)
	resolver := &fakeResolver{out: []IdentityResult{
		{EntityType: "k8s_cluster", SourceID: "cluster-a", Status: "matched", CIID: &ciCluster, CanonicalKey: "k8s-cluster:cluster-a", Reason: "projection"},
		{EntityType: "k8s_node", SourceID: "cluster-a/node-a", Status: "ambiguous", Reason: "two projection rows"},
		{EntityType: "device", SourceID: infrasyncbiz.DeviceSourceID("fp-7"), Status: "matched", CIID: &ciDevice, CanonicalKey: "device:7"},
	}}
	repo := &fakeRepo{eps: []model.Episode{ep}, inc: map[uint64]*model.Incident{inc.ID: inc}}
	fpCalls := 0
	scanner := NewScanner(repo, resolver, func(_ context.Context, id uint64) (string, error) {
		fpCalls++
		require.EqualValues(t, 7, id)
		return "fp-7", nil
	}, ScannerOptions{BatchSize: 10})

	n, err := scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, 1, fpCalls)
	require.Len(t, resolver.items, 3, "only trusted identities are sent to CMDB")
	for _, item := range resolver.items {
		require.NotEqual(t, "pay", item.SourceID, "weak label must not be resolved as an identity")
	}
	var byRole = map[string]model.ResourceMatch{}
	for _, m := range repo.matches {
		byRole[m.Role] = m
	}
	require.Equal(t, model.ResourceMatchMatched, byRole[model.ResourceRoleCluster].Status)
	require.EqualValues(t, 42, *byRole[model.ResourceRoleCluster].CIID)
	require.Equal(t, model.ResourceMatchAmbiguous, byRole[model.ResourceRoleHost].Status)
	require.Equal(t, model.ResourceMatchMatched, byRole[model.ResourceRoleTarget].Status)
	require.Equal(t, model.ResourceMatchCandidate, byRole[model.ResourceRoleService].Status)
	require.Nil(t, byRole[model.ResourceRoleService].CIID)
	var evidence map[string]any
	require.NoError(t, json.Unmarshal([]byte(byRole[model.ResourceRoleService].EvidenceJSON), &evidence))
	require.Equal(t, "label.service", evidence["basis"])

	// A second pass is a no-op because the cursor advanced.
	n, err = scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestScannerFailClosedWhenResolverUnavailable(t *testing.T) {
	ctx := context.Background()
	inc := &model.Incident{ID: 12, LabelsJSON: `{}`}
	ep := model.Episode{ID: 4, Scope: "native:default", ClusterUID: "cluster-a", InstanceID: &inc.ID}
	repo := &fakeRepo{eps: []model.Episode{ep}, inc: map[uint64]*model.Incident{inc.ID: inc}}
	scanner := NewScanner(repo, nil, nil, ScannerOptions{BatchSize: 10})
	n, err := scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Len(t, repo.matches, 1)
	require.Equal(t, model.ResourceMatchUnavailable, repo.matches[0].Status)
	require.Contains(t, repo.matches[0].EvidenceJSON, "resolver_not_configured")
	require.Equal(t, PolicyVersion, repo.matches[0].PolicyVersion)
}

func TestScannerDoesNotOverwriteRevisionAndStoresTimestamps(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	observed := now.Add(-time.Minute)
	stale := now.Add(time.Hour)
	inc := &model.Incident{ID: 13, LabelsJSON: `{}`}
	ep := model.Episode{ID: 5, Scope: "active:default", ClusterUID: "cluster-b", InstanceID: &inc.ID}
	resolver := &fakeResolver{out: []IdentityResult{{
		EntityType: "k8s_cluster", SourceID: "cluster-b", Status: "stale",
		ObservedAt: &observed, StaleAt: &stale, Reason: "projection expired",
	}}}
	repo := &fakeRepo{eps: []model.Episode{ep}, inc: map[uint64]*model.Incident{inc.ID: inc}}
	scanner := NewScanner(repo, resolver, nil, ScannerOptions{BatchSize: 10})
	_, err := scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Len(t, repo.matches, 1)
	m := repo.matches[0]
	require.Equal(t, model.ResourceMatchStale, m.Status)
	require.Equal(t, MatchRevision, m.Revision)
	require.Equal(t, PolicyVersion, m.PolicyVersion)
	require.NotNil(t, m.ObservedAt)
	require.True(t, m.ObservedAt.Equal(observed))
	require.NotNil(t, m.StaleAt)
	require.True(t, m.StaleAt.Equal(stale))
}
