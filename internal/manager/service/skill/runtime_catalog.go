package skill

import (
	"context"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/runtime/v3/chatruntime"
	managerbizskill "github.com/abelit/nexus-hilbert/internal/manager/biz/skill"
	skillcore "github.com/abelit/nexus-hilbert/internal/skill"
)

// RuntimeCatalog projects SKILL.md metadata into the Manager skill inventory.
// customSources optionally maps skill names to the custom skill source
// ("manual" / "ai"); matching entries are marked editable.
func RuntimeCatalog(registry *chatruntime.SkillRegistry, customSources func(context.Context) map[string]string) func(context.Context) []managerbizskill.SkillSummary {
	return func(ctx context.Context) []managerbizskill.SkillSummary {
		if registry == nil {
			return nil
		}
		var custom map[string]string
		if customSources != nil {
			custom = customSources(ctx)
		}
		var out []managerbizskill.SkillSummary
		for _, sk := range registry.All() {
			if sk == nil || sk.Name == "" {
				continue
			}
			scope := skillcore.ScopeManager
			if sk.Metadata.NexusHilbert.Scope == string(skillcore.ScopeHost) {
				scope = skillcore.ScopeHost
			}
			source := sk.Provenance.Source
			if source == "" {
				source = "builtin"
			}
			editable := false
			if customSrc, ok := custom[sk.Name]; ok && customSrc != "" {
				source = customSrc
				editable = true
			}
			out = append(out, managerbizskill.SkillSummary{
				Key:           sk.Name,
				Name:          sk.Name,
				Description:   sk.Description,
				Class:         skillcore.ClassSafe,
				Scope:         scope,
				Category:      "skill",
				Params:        []managerbizskill.SkillParamDef{},
				Source:        source,
				InventoryOnly: true,
				Editable:      editable,
			})
		}
		return out

	}
}
