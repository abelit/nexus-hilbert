package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	chatruntime "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/runtime/v3/chatruntime"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/marketplace"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	skillcore "github.com/abelit/nexus-hilbert/internal/skill"
)

// Source values for user-authored skills stored under the skills root.
const (
	SourceManual = "manual"
	SourceAI     = "ai"
)

var customSkillNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{0,63}$`)

// CustomSkillActivation is the editable activation block of a custom skill.
type CustomSkillActivation struct {
	Mode     string   `json:"mode,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
}

// CustomSkillInput is the create/update payload for a custom skill.
type CustomSkillInput struct {
	Name        string                `json:"name,omitempty"`
	Description string                `json:"description,omitempty"`
	WhenToUse   string                `json:"when_to_use,omitempty"`
	Activation  CustomSkillActivation `json:"activation,omitempty"`
	Body        string                `json:"body,omitempty"`
	Content     string                `json:"content,omitempty"`
	Source      string                `json:"-"`
}

// CustomSkillView is the read model returned to HTTP callers and the editor.
type CustomSkillView struct {
	Name        string                `json:"name"`
	Description string                `json:"description"`
	WhenToUse   string                `json:"when_to_use,omitempty"`
	Activation  CustomSkillActivation `json:"activation,omitempty"`
	Body        string                `json:"body,omitempty"`
	Content     string                `json:"content"`
	Source      string                `json:"source"`
}

type customSkillFrontmatter struct {
	Name        string                `yaml:"name"`
	Description string                `yaml:"description"`
	WhenToUse   string                `yaml:"when_to_use"`
	Version     any                   `yaml:"version"`
	Activation  CustomSkillActivation `yaml:"activation"`
}

// RenderCustomSkillContent renders and validates a SKILL.md document from
// structured input, preserving unknown frontmatter keys from existing.
func RenderCustomSkillContent(in CustomSkillInput, existing map[string]any) (string, error) {
	name := strings.TrimSpace(in.Name)
	if !customSkillNameRe.MatchString(name) {
		return "", fmt.Errorf("%w: name must match [a-z0-9][a-z0-9_]{0,63}", errs.ErrInvalid)
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		return "", fmt.Errorf("%w: description required", errs.ErrInvalid)
	}
	fm := make(map[string]any, len(existing)+4)
	for k, v := range existing {
		fm[k] = v
	}
	fm["name"] = name
	fm["description"] = desc
	if when := strings.TrimSpace(in.WhenToUse); when != "" {
		fm["when_to_use"] = when
	} else {
		delete(fm, "when_to_use")
	}
	if in.Activation.Mode != "" {
		act := map[string]any{"mode": in.Activation.Mode}
		if len(in.Activation.Keywords) > 0 {
			act["keywords"] = in.Activation.Keywords
		}
		fm["activation"] = act
	} else {
		delete(fm, "activation")
	}
	head, err := yaml.Marshal(fm)
	if err != nil {
		return "", err
	}
	body := strings.TrimLeft(in.Body, "\n")
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	content := "---\n" + string(head) + "---\n\n" + body
	if err := validateCustomSkillContent(content); err != nil {
		return "", err
	}
	return content, nil
}

func parseSkillDocument(content string) (map[string]any, []byte, string, error) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return map[string]any{}, nil, content, nil
	}
	rest := normalized[len("---\n"):]
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return nil, nil, "", fmt.Errorf("%w: SKILL.md frontmatter is not closed", errs.ErrInvalid)
	}
	rawYAML := rest[:idx]
	body := rest[idx+len("\n---"):]
	body = strings.TrimLeft(body, "\n")
	fm := map[string]any{}
	if err := yaml.Unmarshal([]byte(rawYAML), &fm); err != nil {
		return nil, nil, "", fmt.Errorf("%w: parse SKILL.md frontmatter: %v", errs.ErrInvalid, err)
	}
	if fm == nil {
		fm = map[string]any{}
	}
	return fm, []byte(rawYAML), body, nil
}

func validateCustomSkillContent(content string) error {
	tmp, err := os.CreateTemp("", "nexus-hilbert-custom-skill-*.md")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if _, _, err := chatruntime.ParseSkillMd(name); err != nil {
		return fmt.Errorf("%w: %v", errs.ErrInvalid, err)
	}
	return nil
}

func validateRawCustomSkillContent(name, content string) error {
	fm, _, _, err := parseSkillDocument(content)
	if err != nil {
		return err
	}
	rawName, _ := fm["name"].(string)
	if strings.TrimSpace(rawName) != name {
		return fmt.Errorf("%w: SKILL.md frontmatter name %q must match %q", errs.ErrInvalid, rawName, name)
	}
	return validateCustomSkillContent(content)
}

func customSkillView(name, content, source string) *CustomSkillView {
	fm, rawYAML, body, err := parseSkillDocument(content)
	if err != nil {
		return &CustomSkillView{Name: name, Content: content, Source: source}
	}
	var meta customSkillFrontmatter
	_ = yaml.Unmarshal(rawYAML, &meta)
	_ = fm
	return &CustomSkillView{
		Name:        name,
		Description: meta.Description,
		WhenToUse:   meta.WhenToUse,
		Activation:  meta.Activation,
		Body:        body,
		Content:     content,
		Source:      source,
	}
}

func customSkillVersion(content string) string {
	fm, _, _, err := parseSkillDocument(content)
	if err != nil {
		return ""
	}
	if v, ok := fm["version"]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func sha256Content(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func (uc *Usecase) customSkillInstallDir(caller Caller, name string) (string, error) {
	root := uc.targetRoot(caller.TenantID)
	if root == "" {
		return "", fmt.Errorf("%w: no install root configured", errs.ErrInvalid)
	}
	installDir := filepath.Join(root, name)
	if !pathHasPrefix(installDir, root) {
		return "", fmt.Errorf("%w: install path escapes root", errs.ErrInvalid)
	}
	return installDir, nil
}

func (uc *Usecase) customCapabilitiesJSON(name string) string {
	caps := CapabilityDeclaration{PackID: name, Skills: []SkillCapabilityRecord{}}
	b, _ := json.Marshal(caps)
	return string(b)
}

func (uc *Usecase) registryHasSkill(name string) bool {
	if _, ok := skillcore.Get(name); ok {
		return true
	}
	if uc.skillReg == nil {
		return false
	}
	for _, existing := range uc.skillReg.SkillNames() {
		if existing == name {
			return true
		}
	}
	return false
}

func (uc *Usecase) CreateCustomSkill(ctx context.Context, caller Caller, in CustomSkillInput) (*CustomSkillView, error) {
	if !caller.IsAdmin() {
		return nil, fmt.Errorf("%w: custom skill changes require admin role", errs.ErrForbidden)
	}
	name := strings.TrimSpace(in.Name)
	if !customSkillNameRe.MatchString(name) {
		return nil, fmt.Errorf("%w: name must match [a-z0-9][a-z0-9_]{0,63}", errs.ErrInvalid)
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = SourceManual
	}
	if source != SourceManual && source != SourceAI {
		return nil, fmt.Errorf("%w: invalid custom skill source %q", errs.ErrInvalid, source)
	}
	installDir, err := uc.customSkillInstallDir(caller, name)
	if err != nil {
		return nil, err
	}
	if existing, err := uc.repo.GetByPackID(ctx, caller.TenantID, name); err == nil && existing != nil {
		return nil, fmt.Errorf("%w: skill %q already exists", errs.ErrConflict, name)
	} else if err != nil && !errors.Is(err, errs.ErrNotFound) {
		return nil, err
	}
	if _, err := os.Stat(installDir); err == nil {
		return nil, fmt.Errorf("%w: skill directory %q already exists", errs.ErrConflict, name)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if uc.registryHasSkill(name) {
		return nil, fmt.Errorf("%w: skill %q already exists in the registry", errs.ErrConflict, name)
	}

	var content string
	if strings.TrimSpace(in.Content) != "" {
		if err := validateRawCustomSkillContent(name, in.Content); err != nil {
			return nil, err
		}
		content = in.Content
	} else {
		in.Name = name
		content, err = RenderCustomSkillContent(in, nil)
		if err != nil {
			return nil, err
		}
	}

	root := uc.targetRoot(caller.TenantID)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp(root, ".custom-"+name+"-")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	if err := os.Rename(tmpDir, installDir); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}

	row := &model.InstalledPack{
		TenantID:         caller.TenantID,
		PackID:           name,
		DisplayName:      name,
		Version:          customSkillVersion(content),
		Source:           source,
		InstallPath:      installDir,
		ManifestSHA256:   sha256Content(content),
		SignatureState:   model.SigStateUnsigned,
		CapabilitiesJSON: uc.customCapabilitiesJSON(name),
		InstalledBy:      caller.UserID,
		InstalledAt:      uc.cfg.Now(),
	}
	if err := uc.repo.Create(ctx, row); err != nil {
		_ = os.RemoveAll(installDir)
		return nil, err
	}
	uc.reloadRegistries()
	uc.log.Info("custom skill created",
		"skill", name, "source", source, "install_path", installDir)
	return customSkillView(name, content, source), nil
}

func (uc *Usecase) UpdateCustomSkill(ctx context.Context, caller Caller, name string, in CustomSkillInput) (*CustomSkillView, error) {
	if !caller.IsAdmin() {
		return nil, fmt.Errorf("%w: custom skill changes require admin role", errs.ErrForbidden)
	}
	name = strings.TrimSpace(name)
	if !customSkillNameRe.MatchString(name) {
		return nil, fmt.Errorf("%w: invalid skill name %q", errs.ErrInvalid, name)
	}
	row, err := uc.repo.GetByPackID(ctx, caller.TenantID, name)
	if err != nil {
		return nil, err
	}
	if row.Source != SourceManual && row.Source != SourceAI {
		return nil, fmt.Errorf("%w: only custom skills can be updated", errs.ErrForbidden)
	}
	installDir, err := uc.customSkillInstallDir(caller, name)
	if err != nil {
		return nil, err
	}
	skillPath := filepath.Join(installDir, "SKILL.md")
	oldBytes, err := os.ReadFile(skillPath)
	if err != nil {
		return nil, err
	}
	var content string
	if strings.TrimSpace(in.Content) != "" {
		if err := validateRawCustomSkillContent(name, in.Content); err != nil {
			return nil, err
		}
		content = in.Content
	} else {
		existingFM, _, _, err := parseSkillDocument(string(oldBytes))
		if err != nil {
			return nil, err
		}
		in.Name = name
		content, err = RenderCustomSkillContent(in, existingFM)
		if err != nil {
			return nil, err
		}
	}
	tmp, err := os.CreateTemp(installDir, ".SKILL.md-*")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return nil, err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return nil, err
	}
	if err := os.Rename(tmpName, skillPath); err != nil {
		_ = os.Remove(tmpName)
		return nil, err
	}

	updated := *row
	updated.DisplayName = name
	updated.Version = customSkillVersion(content)
	updated.ManifestSHA256 = sha256Content(content)
	updated.CapabilitiesJSON = uc.customCapabilitiesJSON(name)
	updated.UpdatedAt = uc.cfg.Now()
	if err := uc.repo.Update(ctx, &updated); err != nil {
		_ = os.WriteFile(skillPath, oldBytes, 0o644)
		return nil, err
	}
	uc.reloadRegistries()
	uc.log.Info("custom skill updated", "skill", name, "install_path", installDir)
	return customSkillView(name, content, row.Source), nil
}

func (uc *Usecase) DeleteCustomSkill(ctx context.Context, caller Caller, name string) error {
	if !caller.IsAdmin() {
		return fmt.Errorf("%w: custom skill changes require admin role", errs.ErrForbidden)
	}
	name = strings.TrimSpace(name)
	if !customSkillNameRe.MatchString(name) {
		return fmt.Errorf("%w: invalid skill name %q", errs.ErrInvalid, name)
	}
	row, err := uc.repo.GetByPackID(ctx, caller.TenantID, name)
	if err != nil {
		return err
	}
	if row.Source != SourceManual && row.Source != SourceAI {
		return fmt.Errorf("%w: only custom skills can be deleted here", errs.ErrForbidden)
	}
	installDir, err := uc.customSkillInstallDir(caller, name)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(installDir); err != nil {
		return err
	}
	if err := uc.repo.DeleteSoft(ctx, caller.TenantID, name); err != nil {
		return err
	}
	uc.reloadRegistries()
	uc.log.Info("custom skill deleted", "skill", name, "install_path", installDir)
	return nil
}

func (uc *Usecase) GetCustomSkill(ctx context.Context, caller Caller, name string) (*CustomSkillView, error) {
	if !caller.IsAdmin() {
		return nil, fmt.Errorf("%w: custom skill changes require admin role", errs.ErrForbidden)
	}
	name = strings.TrimSpace(name)
	if !customSkillNameRe.MatchString(name) {
		return nil, fmt.Errorf("%w: invalid skill name %q", errs.ErrInvalid, name)
	}
	row, err := uc.repo.GetByPackID(ctx, caller.TenantID, name)
	if err != nil {
		return nil, err
	}
	if row.Source != SourceManual && row.Source != SourceAI {
		return nil, fmt.Errorf("%w: only custom skills can be edited", errs.ErrForbidden)
	}
	installDir, err := uc.customSkillInstallDir(caller, name)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(installDir, "SKILL.md"))
	if err != nil {
		return nil, err
	}
	return customSkillView(name, string(raw), row.Source), nil
}

// CustomSkillSources returns active custom skill pack IDs mapped to their
// source ("manual" / "ai") for the skill catalog editable marker.
func (uc *Usecase) CustomSkillSources(ctx context.Context) (map[string]string, error) {
	rows, err := uc.repo.List(ctx, 0)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, row := range rows {
		if row == nil {
			continue
		}
		if row.Source == SourceManual || row.Source == SourceAI {
			out[row.PackID] = row.Source
		}
	}
	return out, nil
}
