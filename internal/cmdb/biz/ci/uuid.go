package ci

import (
	"strings"

	"github.com/google/uuid"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// DeterministicUUID derives the stable uuid identifier for a model instance
// from its legacy identifying value. A value that is already a UUID is kept
// verbatim; every other value maps to the same UUIDv5 on repeated runs, which
// lets migrations and model writes agree on identity without a lookup table.
func DeterministicUUID(modelName, value string) string {
	if parsed, err := uuid.Parse(value); err == nil {
		return parsed.String()
	}
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("cmdb:"+modelName+":"+value)).String()
}

// rawAttrValue reads a raw, name-keyed write value for one attribute id.
func rawAttrValue(set *AttributeSet, raw map[string]any, attrID model.ID) (any, bool) {
	if set == nil || attrID == 0 {
		return nil, false
	}
	for key, value := range raw {
		if id, ok := set.ResolveAttrID(key); ok && id == attrID {
			return value, true
		}
	}
	return nil, false
}

// normalizedAttrValue reads a normalized, id-keyed write value.
func normalizedAttrValue(set *AttributeSet, values map[model.ID]any, attrID model.ID) (any, bool) {
	if attrID == 0 {
		return nil, false
	}
	value, ok := values[attrID]
	return value, ok
}

// rawStringForAttrs returns the first non-empty string value among the named
// attributes of a raw write.
func rawStringForAttrs(set *AttributeSet, raw map[string]any, names ...string) string {
	if set == nil {
		return ""
	}
	for _, name := range names {
		id := set.SpecsAttrID(name)
		if id == 0 {
			continue
		}
		if value, ok := rawAttrValue(set, raw, id); ok {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

// rawSeed extracts the most human-meaningful value from a built-in node write
// so a deterministic uuid can preserve duplicate-name rejection.
func rawSeed(set *AttributeSet, raw map[string]any) string {
	if set == nil {
		return ""
	}
	candidates := []string{"name", "alias"}
	if set.ShowAttr.Name != "" {
		candidates = append([]string{set.ShowAttr.Name}, candidates...)
	}
	if set.UniqueAttr.Name != "" && set.UniqueAttr.Name != "uuid" {
		candidates = append(candidates, set.UniqueAttr.Name)
	}
	candidates = append(candidates, "region_name", "idc_name", "room_name", "rack_name", "hostname", "ip", "cidr")
	if seed := rawStringForAttrs(set, raw, candidates...); seed != "" {
		return seed
	}
	// Fall back to the first non-empty string in attribute order so a write
	// with only an unexpected label field still gets a stable uuid.
	ids := make([]model.ID, 0, len(set.Specs))
	for id := range set.Specs {
		ids = append(ids, id)
	}
	sortModelIDs(ids)
	for _, id := range ids {
		if value, ok := rawAttrValue(set, raw, id); ok {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

// normalizedSeed is rawSeed for an already-normalized write.
func normalizedSeed(set *AttributeSet, values map[model.ID]any) string {
	if set == nil {
		return ""
	}
	candidates := []string{"name", "alias"}
	if set.ShowAttr.Name != "" {
		candidates = append([]string{set.ShowAttr.Name}, candidates...)
	}
	if set.UniqueAttr.Name != "" && set.UniqueAttr.Name != "uuid" {
		candidates = append(candidates, set.UniqueAttr.Name)
	}
	candidates = append(candidates, "region_name", "idc_name", "room_name", "rack_name", "hostname", "ip", "cidr")
	for _, name := range candidates {
		id := set.SpecsAttrID(name)
		if id == 0 {
			continue
		}
		if value, ok := normalizedAttrValue(set, values, id); ok {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func sortModelIDs(ids []model.ID) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
}

// ensureUUIDInRaw adds the deterministic uuid to a raw write when the model
// identifies by uuid and the caller did not supply one.
func ensureUUIDInRaw(set *AttributeSet, raw map[string]any, seed string) {
	if set == nil || set.UniqueAttr.Name != "uuid" || seed == "" {
		return
	}
	if value, ok := rawAttrValue(set, raw, set.UniqueAttrID); ok && !isEmptyValue(value) {
		return
	}
	raw[set.UniqueAttr.Name] = DeterministicUUID(set.Type.Name, seed)
}

// ensureUUIDInValues adds the deterministic uuid to a normalized write when the
// model identifies by uuid and the caller did not supply one.
func ensureUUIDInValues(set *AttributeSet, values map[model.ID]any, seed string) {
	if set == nil || set.UniqueAttr.Name != "uuid" || seed == "" {
		return
	}
	if value, ok := values[set.UniqueAttrID]; ok && !isEmptyValue(value) {
		return
	}
	values[set.UniqueAttrID] = DeterministicUUID(set.Type.Name, seed)
}
