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
