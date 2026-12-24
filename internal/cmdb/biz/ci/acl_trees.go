package ci

import (
	"context"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// nodeAllowed evaluates read permission for one tree node. In shadow mode a
// would-deny is logged and the node remains visible; enforce mode filters it.
func (u *Usecase) nodeAllowed(ctx context.Context, subject ACLSubject, id, typeID model.ID, policies []ACLPolicy, mode ACLMode) bool {
	decision := EvaluateACL(ACLModeEnforce, subject,
		ACLResource{Type: ACLResourceCI, ID: id, ModelID: typeID}, ACLActionRead, policies)
	u.recordACLDecision(&decision, ACLActionRead)
	if decision.Allowed {
		return true
	}
	if mode == ACLModeEnforce {
		return false
	}
	u.log.Warn("cmdb: tree acl shadow would deny",
		"action", ACLActionRead, "resource_type", ACLResourceCI,
		"resource_id", id, "reason", decision.Reason)
	return true
}

// DCIMTreeAuthorized returns the data-centre tree with read-denied nodes (and
// their subtrees) removed in enforce mode; shadow logs would-deny and returns
// the full tree.
func (u *Usecase) DCIMTreeAuthorized(ctx context.Context, subject ACLSubject) (*DCIMTree, error) {
	tree, err := u.DCIMTree(ctx)
	if err != nil {
		return nil, err
	}
	mode := u.ACLMode()
	if mode == ACLModeOff || tree == nil {
		return tree, nil
	}
	policies, err := u.policiesForReadRedaction(ctx)
	if err != nil {
		if mode == ACLModeShadow {
			u.log.Warn("cmdb: dcim tree shadow acl unavailable", "err", err)
			return tree, nil
		}
		return nil, err
	}
	var filter func([]DCIMNode) []DCIMNode
	filter = func(nodes []DCIMNode) []DCIMNode {
		out := make([]DCIMNode, 0, len(nodes))
		for _, node := range nodes {
			if !u.nodeAllowed(ctx, subject, node.ID, node.TypeID, policies, mode) {
				continue
			}
			node.Children = filter(node.Children)
			if node.RackCount != nil {
				count := int64(len(node.Children))
				node.RackCount = &count
			}
			out = append(out, node)
		}
		return out
	}
	tree.Nodes = filter(tree.Nodes)
	if tree.Nodes == nil {
		tree.Nodes = []DCIMNode{}
	}
	return tree, nil
}

// IPAMTreeAuthorized returns the IPAM tree with read-denied nodes (and their
// subtrees) removed in enforce mode; shadow logs would-deny and returns all.
func (u *Usecase) IPAMTreeAuthorized(ctx context.Context, subject ACLSubject) (*IPAMTree, error) {
	tree, err := u.IPAMTree(ctx)
	if err != nil {
		return nil, err
	}
	mode := u.ACLMode()
	if mode == ACLModeOff || tree == nil {
		return tree, nil
	}
	policies, err := u.policiesForReadRedaction(ctx)
	if err != nil {
		if mode == ACLModeShadow {
			u.log.Warn("cmdb: ipam tree shadow acl unavailable", "err", err)
			return tree, nil
		}
		return nil, err
	}
	var filter func([]IPAMNode) []IPAMNode
	filter = func(nodes []IPAMNode) []IPAMNode {
		out := make([]IPAMNode, 0, len(nodes))
		for _, node := range nodes {
			if !u.nodeAllowed(ctx, subject, node.ID, node.TypeID, policies, mode) {
				continue
			}
			node.Children = filter(node.Children)
			out = append(out, node)
		}
		return out
	}
	tree.Nodes = filter(tree.Nodes)
	if tree.Nodes == nil {
		tree.Nodes = []IPAMNode{}
	}
	return tree, nil
}

func (u *Usecase) filterHitsByRead(ctx context.Context, subject ACLSubject, hits []SearchHit) ([]SearchHit, error) {
	mode := u.ACLMode()
	if mode == ACLModeOff || len(hits) == 0 {
		return hits, nil
	}
	policies, err := u.policiesForReadRedaction(ctx)
	if err != nil {
		if mode == ACLModeShadow {
			u.log.Warn("cmdb: list shadow acl unavailable", "err", err)
			return hits, nil
		}
		return nil, err
	}
	out := make([]SearchHit, 0, len(hits))
	for _, hit := range hits {
		if u.nodeAllowed(ctx, subject, hit.ID, hit.TypeID, policies, mode) {
			out = append(out, hit)
		}
	}
	return out, nil
}

// ListSubnetAddressesAuthorized lists a subnet's addresses and removes
// read-denied rows in enforce mode; shadow logs would-deny and keeps rows.
func (u *Usecase) ListSubnetAddressesAuthorized(ctx context.Context, subject ACLSubject, subnetID model.ID, page, size int) (*SubnetAddresses, error) {
	got, err := u.ListSubnetAddresses(ctx, subnetID, page, size)
	if err != nil || got == nil || u.ACLMode() == ACLModeOff {
		return got, err
	}
	filtered, err := u.filterHitsByRead(ctx, subject, got.Items)
	if err != nil {
		return nil, err
	}
	sp := &SearchPage{Hits: filtered, NumFound: int64(len(filtered)), Page: got.Page}
	if err := u.redactSearchHits(ctx, subject, sp); err != nil {
		return nil, err
	}
	got.Items = sp.Hits
	got.NumFound = int64(len(sp.Hits))
	return got, nil
}

// ServerRoomRacksAuthorized lists a room's racks with read-denied racks
// removed, redacted values and counters recomputed from the visible rows.
func (u *Usecase) ServerRoomRacksAuthorized(ctx context.Context, subject ACLSubject, roomID model.ID, query string) (*RackList, error) {
	list, err := u.ServerRoomRacks(ctx, roomID, query)
	if err != nil || list == nil || list.Page == nil || u.ACLMode() == ACLModeOff {
		return list, err
	}
	filtered, err := u.filterHitsByRead(ctx, subject, list.Page.Hits)
	if err != nil {
		return nil, err
	}
	sp := &SearchPage{Hits: filtered, NumFound: int64(len(filtered)), Page: list.Page.Page}
	if err := u.redactSearchHits(ctx, subject, sp); err != nil {
		return nil, err
	}
	list.Page = sp
	selected := make([]model.ID, 0, len(sp.Hits))
	for _, hit := range sp.Hits {
		selected = append(selected, hit.ID)
	}
	list.RackIDs = selected
	list.Counter = RackCounters{RackCount: int64(len(selected))}
	if len(selected) == 0 {
		return list, nil
	}
	env, err := u.rackEnv(ctx)
	if err != nil {
		return nil, err
	}
	heights, err := u.repo.ValuesForAttribute(ctx, env.unitCount, selected)
	if err != nil {
		return nil, err
	}
	frees, err := u.repo.ValuesForAttribute(ctx, env.freeUnits, selected)
	if err != nil {
		return nil, err
	}
	for _, id := range selected {
		height, ok := lastIntValue(heights[id])
		if !ok {
			continue
		}
		list.Counter.UnitCount += int64(height)
		free, ok := lastIntValue(frees[id])
		if !ok {
			free = height
		}
		list.Counter.UsedCount += int64(height - free)
	}
	counts, err := u.repo.ChildCountsOfModel(ctx, selected, 0)
	if err != nil {
		return nil, err
	}
	for _, total := range counts {
		list.Counter.DeviceCount += total
	}
	return list, nil
}

// IPAMSummaryAuthorized lists a subnet summary with read-denied rows removed
// and address totals recomputed from the visible rows.
func (u *Usecase) IPAMSummaryAuthorized(ctx context.Context, subject ACLSubject, parentID model.ID) (*SubnetSummary, error) {
	out, err := u.IPAMSummary(ctx, parentID)
	if err != nil || out == nil || u.ACLMode() == ACLModeOff {
		return out, err
	}
	policies, err := u.policiesForReadRedaction(ctx)
	if err != nil {
		if u.ACLMode() == ACLModeShadow {
			u.log.Warn("cmdb: ipam summary shadow acl unavailable", "err", err)
			return out, nil
		}
		return nil, err
	}
	mode := u.ACLMode()
	kept := make([]map[string]any, 0, len(out.Subnets))
	counts := SubnetSummary{Subnets: kept}
	for _, row := range out.Subnets {
		id, _ := row["_id"].(model.ID)
		typeID, _ := row["_type"].(model.ID)
		if id > 0 && typeID > 0 && !u.nodeAllowed(ctx, subject, id, typeID, policies, mode) {
			continue
		}
		counts.Subnets = append(counts.Subnets, row)
		counts.AddressNum += int64(counterOf(row, AttrHostsCount))
		counts.AddressFreeNum += int64(counterOf(row, AttrFreeCount))
		counts.AddressAssignNum += int64(counterOf(row, AttrAssignCount))
		counts.AddressUsedNum += int64(counterOf(row, AttrUsedCount))
	}
	counts.SubnetNum = int64(len(counts.Subnets))
	counts.AddressUnassignNum = counts.AddressNum - counts.AddressAssignNum
	counts.AddressUsedFreeNum = counts.AddressNum - counts.AddressUsedNum
	return &counts, nil
}
