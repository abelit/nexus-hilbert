package ci

import (
	"context"
	"fmt"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// GetAuthorized reads one instance and, in enforce mode, omits secret values
// and sensitive values without read_sensitive. Shadow mode logs would-deny but
// preserves the pre-ACL response; off mode is unchanged.
func (u *Usecase) GetAuthorized(ctx context.Context, subject ACLSubject, ciID model.ID, fields []string, key RetKey) (*Instance, error) {
	item, err := u.Get(ctx, ciID, fields, key)
	if err != nil {
		return nil, err
	}
	mode := u.ACLMode()
	if mode == ACLModeOff {
		return item, nil
	}
	policies, err := u.policiesForReadRedaction(ctx)
	if err != nil {
		if mode == ACLModeShadow {
			u.log.Warn("cmdb: read shadow acl unavailable", "err", err)
			return item, nil
		}
		return nil, err
	}
	set, err := u.types.ResolveForCI(ctx, fmt.Sprint(item.TypeID))
	if err != nil {
		return nil, err
	}
	if set != nil {
		u.redactValues(ctx, subject, item.ID, item.TypeID, set, item.Values, policies, mode)
	}
	return item, nil
}

// ListByTypeAuthorized lists a model's instances with the same read-time
// sensitivity redaction as GetAuthorized.
func (u *Usecase) ListByTypeAuthorized(ctx context.Context, subject ACLSubject, ref string, page, size int, fields []string, key RetKey) (*InstancePage, error) {
	return u.listByTypeAuthorized(ctx, subject, ref, page, size, fields, key, false)
}

// ListByTypeWithFilesAuthorized is ListByTypeAuthorized with file metadata
// included for the resource table.
func (u *Usecase) ListByTypeWithFilesAuthorized(ctx context.Context, subject ACLSubject, ref string, page, size int, fields []string, key RetKey) (*InstancePage, error) {
	return u.listByTypeAuthorized(ctx, subject, ref, page, size, fields, key, true)
}

func (u *Usecase) listByTypeAuthorized(ctx context.Context, subject ACLSubject, ref string, page, size int, fields []string, key RetKey, includeFiles bool) (*InstancePage, error) {
	var (
		got *InstancePage
		err error
	)
	if includeFiles {
		got, err = u.ListByTypeWithFiles(ctx, ref, page, size, fields, key)
	} else {
		got, err = u.ListByType(ctx, ref, page, size, fields, key)
	}
	if err != nil {
		return nil, err
	}
	mode := u.ACLMode()
	if mode == ACLModeOff || got == nil || len(got.Items) == 0 {
		return got, nil
	}
	policies, err := u.policiesForReadRedaction(ctx)
	if err != nil {
		if mode == ACLModeShadow {
			u.log.Warn("cmdb: list shadow acl unavailable", "err", err)
			return got, nil
		}
		return nil, err
	}
	set, err := u.resolveSet(ctx, ref)
	if err != nil {
		return nil, err
	}
	for i := range got.Items {
		u.redactValues(ctx, subject, got.Items[i].ID, got.Items[i].TypeID, set, got.Items[i].Values, policies, mode)
	}
	return got, nil
}

func (u *Usecase) policiesForReadRedaction(ctx context.Context) ([]ACLPolicy, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(ACLPolicyRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	return u.aclPoliciesForDecision(ctx, repo)
}

func readSensitivity(spec AttributeSpec) string {
	sensitivity := strings.ToLower(strings.TrimSpace(spec.Sensitivity))
	if sensitivity == "" {
		return "public"
	}
	return sensitivity
}

func findReadSpec(set *AttributeSet, key string) (AttributeSpec, bool) {
	if set == nil {
		return AttributeSpec{}, false
	}
	if id, ok := set.ByName[key]; ok {
		if spec, exists := set.Specs[id]; exists {
			return spec, true
		}
	}
	if id, ok := set.ByAlias[key]; ok {
		if spec, exists := set.Specs[id]; exists {
			return spec, true
		}
	}
	return AttributeSpec{}, false
}

// redactValues removes secret and (in enforce mode) non-permitted sensitive
// fields. Shadow logs the would-deny decision without filtering.
func (u *Usecase) redactValues(ctx context.Context, subject ACLSubject, ciID, typeID model.ID, set *AttributeSet, values map[string]any, policies []ACLPolicy, mode ACLMode) {
	if len(values) == 0 || set == nil {
		return
	}
	for key := range values {
		spec, ok := findReadSpec(set, key)
		if !ok {
			continue
		}
		sensitivity := readSensitivity(spec)
		if sensitivity != "secret" && sensitivity != "sensitive" {
			continue
		}
		decision := EvaluateACL(ACLModeEnforce, subject,
			ACLResource{Type: ACLResourceCI, ID: ciID, ModelID: typeID},
			ACLActionReadSensitive, policies)
		u.recordACLDecision(&decision, ACLActionReadSensitive)
		// A secret is never returned by an ordinary read, even when
		// read_sensitive is granted; password reveal has its own endpoint.
		allowed := decision.Allowed && sensitivity != "secret"
		if allowed {
			continue
		}
		if mode == ACLModeEnforce {
			delete(values, key)
			continue
		}
		u.log.Warn("cmdb: read acl shadow would deny",
			"action", ACLActionReadSensitive, "resource_type", ACLResourceCI,
			"resource_id", ciID, "field", key, "reason", decision.Reason)
	}
}

func (u *Usecase) redactSearchHits(ctx context.Context, subject ACLSubject, page *SearchPage) error {
	mode := u.ACLMode()
	if page == nil || mode == ACLModeOff || len(page.Hits) == 0 {
		return nil
	}
	policies, err := u.policiesForReadRedaction(ctx)
	if err != nil {
		if mode == ACLModeShadow {
			u.log.Warn("cmdb: search shadow acl unavailable", "err", err)
			return nil
		}
		return err
	}
	typeSets := map[model.ID]*AttributeSet{}
	for i := range page.Hits {
		hit := &page.Hits[i]
		set := typeSets[hit.TypeID]
		if set == nil {
			loaded, err := u.typeSetFor(ctx, hit.TypeID)
			if err != nil {
				return err
			}
			typeSets[hit.TypeID] = loaded
			set = loaded
		}
		u.redactValues(ctx, subject, hit.ID, hit.TypeID, set, hit.Values, policies, mode)
	}
	return nil
}
