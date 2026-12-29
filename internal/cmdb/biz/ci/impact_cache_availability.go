package ci

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// cacheClusterSuppressesMemberFailure decides whether a structural climb from a
// cache member to its cluster should be kept as context only. A single replica
// failure must not mark the whole cluster failed while a primary remains and
// the remaining members still satisfy min_available_replicas.
func (u *Usecase) impactCacheClusterSuppressesMemberFailure(
	ctx context.Context,
	graph ImpactGraphRepo,
	visibility *impactVisibility,
	memberID, containerID model.ID,
	include, exclude map[string]bool,
	asOf *time.Time,
	confidenceMin *float64,
) (bool, string, error) {
	cis, err := u.repo.LoadCIs(ctx, []model.ID{memberID, containerID})
	if err != nil {
		return false, "", err
	}
	memberCI, containerCI := cis[memberID], cis[containerID]
	if memberCI == nil || containerCI == nil {
		return false, "", nil
	}
	memberSet, err := u.types.ResolveForCI(ctx, fmt.Sprint(memberCI.TypeID))
	if err != nil {
		return false, "", err
	}
	containerSet, err := u.types.ResolveForCI(ctx, fmt.Sprint(containerCI.TypeID))
	if err != nil {
		return false, "", err
	}
	if memberSet == nil || containerSet == nil ||
		memberSet.Type.Name != "cache_mw_instance" || containerSet.Type.Name != "cache_mw_cluster" {
		return false, "", nil
	}

	edges, err := graph.ImpactEdges(ctx, []model.ID{containerID})
	if err != nil {
		return false, "", err
	}
	if visibility != nil {
		edges = visibility.filterEdges(edges)
	}
	memberIDs := []model.ID{memberID}
	for _, edge := range edges {
		if !impactEdgeAllowed(edge, include, exclude, asOf, confidenceMin) {
			continue
		}
		container, member, ok := impactStructuralContainer(edge)
		if !ok || container != containerID || member == memberID || member == 0 {
			continue
		}
		memberIDs = append(memberIDs, member)
	}
	if len(memberIDs) < 2 {
		return false, "", nil
	}
	ids := append([]model.ID{containerID}, memberIDs...)
	rows, err := u.repo.ValueRowsForCIs(ctx, ids)
	if err != nil {
		return false, "", err
	}
	roleOf := func(ciID model.ID) string {
		for _, name := range []string{"ha_role", "cluster_role", "inst_role", "role"} {
			if attrID, ok := memberSet.ByName[name]; ok {
				for _, row := range rows[ciID] {
					if row.AttrID == attrID {
						return strings.ToLower(strings.TrimSpace(valueLabel(row)))
					}
				}
			}
		}
		return ""
	}
	startRole := roleOf(memberID)
	if !isCacheReplicaRole(startRole) {
		return false, "", nil
	}
	remaining := 0
	primaryAlive := false
	for _, id := range memberIDs {
		if id == memberID {
			continue
		}
		remaining++
		if isCachePrimaryRole(roleOf(id)) {
			primaryAlive = true
		}
	}
	if remaining == 0 || !primaryAlive {
		return false, "", nil
	}
	minAvailable := impactCacheClusterInt(rows[containerID], containerSet, "min_available_replicas")
	if minAvailable > 0 && remaining < minAvailable {
		return false, "", nil
	}
	if minAvailable > 0 {
		return true, fmt.Sprintf("single cache replica failure; %d remaining members satisfy min_available_replicas %d", remaining, minAvailable), nil
	}
	return true, fmt.Sprintf("single cache replica failure; primary remains with %d other member(s)", remaining), nil
}

func isCacheReplicaRole(role string) bool {
	switch role {
	case "replica", "secondary", "slave", "standby":
		return true
	}
	return false
}

func isCachePrimaryRole(role string) bool {
	switch role {
	case "primary", "master", "leader":
		return true
	}
	return false
}

func impactCacheClusterInt(rows []ValueRow, set *AttributeSet, names ...string) int {
	for _, name := range names {
		attrID, ok := set.ByName[name]
		if !ok {
			continue
		}
		for _, row := range rows {
			if row.AttrID != attrID {
				continue
			}
			text := strings.TrimSpace(valueLabel(row))
			if text == "" {
				continue
			}
			if v, err := strconv.Atoi(text); err == nil && v > 0 {
				return v
			}
			if f, err := strconv.ParseFloat(text, 64); err == nil && f > 0 {
				return int(f)
			}
		}
	}
	return 0
}
