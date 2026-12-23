package citype

import (
	"strings"

	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

// Data classification levels for CMDB attributes. The classification is
// metadata for consumers and audit policy; ordinary reads still apply the
// existing storage-level masking for secret attributes.
const (
	SensitivityPublic    = "public"
	SensitivityInternal  = "internal"
	SensitivitySensitive = "sensitive"
	SensitivitySecret    = "secret"
)

// SensitivityClass derives the field classification from the attribute's
// storage flags and name, with an explicit `option.sensitivity` override when
// it names a known level. Password, link and file attributes are always secret;
// computed attributes may expose cross-resource data and are treated as
// sensitive unless explicitly classified.
func SensitivityClass(a citypemodel.Attribute) string {
	if a.IsPassword || a.IsLink || a.IsFile {
		return SensitivitySecret
	}
	if raw, ok := a.Option["sensitivity"].(string); ok {
		switch level := strings.ToLower(strings.TrimSpace(raw)); level {
		case SensitivityPublic, SensitivityInternal, SensitivitySensitive, SensitivitySecret:
			return level
		}
	}
	if a.IsComputed || a.IsReference {
		return SensitivitySensitive
	}
	name := strings.ToLower(strings.TrimSpace(a.Name))
	for _, token := range []string{"password", "passwd", "secret", "token", "credential", "private_key", "api_key", "access_key"} {
		if strings.Contains(name, token) {
			return SensitivitySecret
		}
	}
	for _, token := range []string{"ip", "mac", "serial", "uuid", "owner", "contact", "email", "phone", "hostname"} {
		if strings.Contains(name, token) {
			return SensitivityInternal
		}
	}
	return SensitivityPublic
}
