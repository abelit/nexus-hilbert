package citype

// The two default attribute sections mirror the grouping already used by the
// biz and product models in production: basic identity/description attributes
// live in 基本信息, while governance, lifecycle and observation attributes live
// in 元信息.
const (
	AttributeGroupBasic = "基本信息"
	AttributeGroupMeta  = "元信息"
)

// metaAttributeNames are the six governance attributes that belong in 元信息.
// Every other attribute defaults to 基本信息 (or the model's existing primary
// section).
var metaAttributeNames = map[string]struct{}{
	"environment": {},
	"data_status": {},
	"data_owner":  {},
	"maintype":    {},
	"subtype":     {},
	"ai_scope":    {},
}

// MetaAttributeNames returns the six standard metadata attributes, in display
// order. They are added to models that lack them and grouped under 元信息.
func MetaAttributeNames() []string {
	return []string{"environment", "data_status", "data_owner", "maintype", "subtype", "ai_scope"}
}

// IsMetaAttributeName reports whether an attribute belongs to the 元信息 group.
func IsMetaAttributeName(name string) bool {
	_, ok := metaAttributeNames[name]
	return ok
}

// DefaultAttributeGroupName returns the default group for an attribute name.
func DefaultAttributeGroupName(name string) string {
	if IsMetaAttributeName(name) {
		return AttributeGroupMeta
	}
	return AttributeGroupBasic
}
