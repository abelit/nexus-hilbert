package citype

import "testing"

func TestDefaultAttributeGroupClassification(t *testing.T) {
	cases := map[string]string{
		"uuid":             AttributeGroupBasic,
		"code":             AttributeGroupBasic,
		"name":             AttributeGroupBasic,
		"alias":            AttributeGroupBasic,
		"description":      AttributeGroupBasic,
		"cpu_count":        AttributeGroupBasic,
		"owner_team":       AttributeGroupBasic,
		"criticality":      AttributeGroupBasic,
		"lifecycle_status": AttributeGroupBasic,
		"observed_at":      AttributeGroupBasic,
		"source_system":    AttributeGroupBasic,
		"failure_domain":   AttributeGroupBasic,
		"environment":      AttributeGroupMeta,
		"data_status":      AttributeGroupMeta,
		"data_owner":       AttributeGroupMeta,
		"maintype":         AttributeGroupMeta,
		"subtype":          AttributeGroupMeta,
		"ai_scope":         AttributeGroupMeta,
	}
	for name, want := range cases {
		if got := DefaultAttributeGroupName(name); got != want {
			t.Errorf("DefaultAttributeGroupName(%q) = %q, want %q", name, got, want)
		}
	}
}
