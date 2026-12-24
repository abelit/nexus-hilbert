// Package alertbinding is the application use case for Alertmanager -> Yida
// form binding configuration. Hilbert is the authoritative store: drafts are
// edited here, publish snapshots them into immutable versions, and rollback
// repoints the active version without rewriting history.
package alertbinding

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const (
	keyPattern = `^[a-z0-9][a-z0-9-]{0,63}$`
	maxNameLen = 128
)

var keyRE = regexp.MustCompile(keyPattern)

// reservedBindingKeys are binding keys that cannot be used:
//   - sync, preview and capabilities collide with static routes registered
//     before /{key}, so a binding with one of these keys could be created but
//     never fetched or edited through the admin API;
//   - fired and resolved collide with legacy Morse delivery_claims keys
//     (delivery_claims.yida_flow.fired / .resolved).
var reservedBindingKeys = map[string]bool{
	"sync":           true,
	"preview":        true,
	"capabilities":   true,
	"sample-sources": true,
	"sample-payload": true,
	"fired":          true,
	"resolved":       true,
}

func validateBindingKey(key string) error {
	if !keyRE.MatchString(key) {
		return fmt.Errorf("%w: binding key must match %s", errs.ErrInvalid, keyPattern)
	}
	if reservedBindingKeys[key] {
		return fmt.Errorf("%w: binding key %q is reserved", errs.ErrInvalid, key)
	}
	return nil
}

// MorseForwarder forwards preview and capabilities calls to nexus-morse.
// Task H5 supplies the production implementation; the use case only holds the
// seam so the admin API can be built and tested independently.
type MorseForwarder interface {
	Preview(ctx context.Context, definition, payload json.RawMessage) (json.RawMessage, error)
	Capabilities(ctx context.Context) (json.RawMessage, error)
	TestSend(ctx context.Context, key string, payload json.RawMessage) (json.RawMessage, error)
}

// BindingView is the list/read shape for one binding row.
type BindingView struct {
	Key           string    `json:"key"`
	Name          string    `json:"name"`
	Enabled       bool      `json:"enabled"`
	Priority      int       `json:"priority"`
	ActiveVersion int       `json:"active_version"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// BindingDetail adds the mutable draft, the active published definition and a
// version summary to BindingView.
type BindingDetail struct {
	BindingView
	Draft      json.RawMessage `json:"draft"`
	Definition json.RawMessage `json:"definition"`
	Versions   []VersionView   `json:"versions"`
}

// VersionView is one published snapshot. Definition is populated only by
// GetVersion; list responses carry the metadata summary.
type VersionView struct {
	Version     int             `json:"version"`
	PublishedBy uint64          `json:"published_by"`
	PublishedAt time.Time       `json:"published_at"`
	Definition  json.RawMessage `json:"definition,omitempty"`
}

// SyncBinding is one published binding in the machine sync snapshot.
// Definition holds the active version's raw JSON; MarshalJSON flattens its
// top-level fields into the binding object for the Morse wire contract.
type SyncBinding struct {
	Key        string          `json:"key"`
	Name       string          `json:"name"`
	Enabled    bool            `json:"enabled"`
	Priority   int             `json:"priority"`
	Version    int             `json:"version"`
	Definition json.RawMessage `json:"definition,omitempty"`
}

// MarshalJSON renders the binding as a flat object containing the row
// metadata and the active definition fields (match, target, fields, events,
// display), never the draft or any nested definition wrapper.
func (b SyncBinding) MarshalJSON() ([]byte, error) {
	fields := make(map[string]json.RawMessage)
	def := bytes.TrimSpace(b.Definition)
	if len(def) > 0 && !bytes.Equal(def, []byte("null")) {
		if err := json.Unmarshal(def, &fields); err != nil {
			return nil, fmt.Errorf("alert binding %q definition: %w", b.Key, err)
		}
	}
	meta := struct {
		Key      string `json:"key"`
		Name     string `json:"name"`
		Enabled  bool   `json:"enabled"`
		Priority int    `json:"priority"`
		Version  int    `json:"version"`
	}{
		Key:      b.Key,
		Name:     b.Name,
		Enabled:  b.Enabled,
		Priority: b.Priority,
		Version:  b.Version,
	}
	rawMeta, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	var metaFields map[string]json.RawMessage
	if err := json.Unmarshal(rawMeta, &metaFields); err != nil {
		return nil, err
	}
	for key, raw := range metaFields {
		fields[key] = raw
	}
	return json.Marshal(fields)
}

// UnmarshalJSON is the inverse of MarshalJSON: it lifts the row metadata out
// of the flat binding object and stores the remaining definition fields in
// Definition. A nested "definition" object is also accepted.
func (b *SyncBinding) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*b = SyncBinding{}
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	unmarshalField := func(name string, target any) error {
		raw, ok := fields[name]
		if !ok {
			return nil
		}
		delete(fields, name)
		return json.Unmarshal(raw, target)
	}
	var out SyncBinding
	if err := unmarshalField("key", &out.Key); err != nil {
		return err
	}
	if err := unmarshalField("name", &out.Name); err != nil {
		return err
	}
	if err := unmarshalField("enabled", &out.Enabled); err != nil {
		return err
	}
	if err := unmarshalField("priority", &out.Priority); err != nil {
		return err
	}
	if err := unmarshalField("version", &out.Version); err != nil {
		return err
	}
	if nested, ok := fields["definition"]; ok {
		delete(fields, "definition")
		out.Definition = nested
	} else if len(fields) > 0 {
		raw, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		out.Definition = raw
	}
	*b = out
	return nil
}

// SyncSnapshot is the full published configuration snapshot polled by Morse.
type SyncSnapshot struct {
	Revision    int64         `json:"revision"`
	Initialized bool          `json:"initialized"`
	GeneratedAt time.Time     `json:"generated_at"`
	Bindings    []SyncBinding `json:"bindings"`
}

// CreateInput is the write shape for a new binding.
type CreateInput struct {
	Key      string          `json:"key"`
	Name     string          `json:"name"`
	Enabled  bool            `json:"enabled"`
	Priority int             `json:"priority"`
	Draft    json.RawMessage `json:"draft"`
}

// UpdateInput is a partial update: nil pointer fields leave the stored value
// untouched; an empty or null Draft leaves the stored draft untouched.
type UpdateInput struct {
	Name     *string         `json:"name"`
	Enabled  *bool           `json:"enabled"`
	Priority *int            `json:"priority"`
	Draft    json.RawMessage `json:"draft"`
}

// Repo is the persistence port the alert-binding use case consumes. It is
// declared here in the consumer so the biz layer does not import data.
type Repo interface {
	ListBindings(ctx context.Context) ([]model.Binding, error)
	GetBinding(ctx context.Context, key string) (*model.Binding, error)
	CreateBinding(ctx context.Context, b *model.Binding) error
	UpdateDraft(ctx context.Context, key, draftJSON string, updatedBy uint64) error
	UpdateMeta(ctx context.Context, key, name string, enabled bool, priority int, updatedBy uint64) error
	DeleteBinding(ctx context.Context, key string) error
	PublishBinding(ctx context.Context, key, defJSON string, publishedBy uint64) (int, error)
	RollbackBinding(ctx context.Context, key string, version int, updatedBy uint64) error
	ListVersions(ctx context.Context, key string) ([]model.Version, error)
	GetVersion(ctx context.Context, key string, version int) (*model.Version, error)
	SyncRows(ctx context.Context) (model.Meta, []model.Binding, map[string]model.Version, error)
}

type Usecase struct {
	repo           Repo
	forwarder      MorseForwarder
	yidaForms      YidaFormFieldsProvider
	sampleProvider SampleAlertProvider
	log            *slog.Logger
}

func NewUsecase(repo Repo, forwarder MorseForwarder, log *slog.Logger) *Usecase {
	if log == nil {
		log = slog.Default()
	}
	return &Usecase{repo: repo, forwarder: forwarder, log: log}
}

// SetYidaFormFieldsProvider wires the optional Yida form metadata lookup.
func (u *Usecase) SetYidaFormFieldsProvider(provider YidaFormFieldsProvider) {
	u.yidaForms = provider
}

func (u *Usecase) List(ctx context.Context) ([]BindingView, error) {
	rows, err := u.repo.ListBindings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BindingView, 0, len(rows))
	for i := range rows {
		out = append(out, *viewFromModel(&rows[i]))
	}
	return out, nil
}

func (u *Usecase) Get(ctx context.Context, key string) (*BindingDetail, error) {
	row, err := u.repo.GetBinding(ctx, key)
	if err != nil {
		return nil, err
	}
	detail := &BindingDetail{
		BindingView: *viewFromModel(row),
		Draft:       json.RawMessage(row.DraftJSON),
	}
	if row.ActiveVersion > 0 {
		active, err := u.repo.GetVersion(ctx, key, row.ActiveVersion)
		if err != nil {
			return nil, err
		}
		detail.Definition = json.RawMessage(active.DefinitionJSON)
	}
	versions, err := u.ListVersions(ctx, key)
	if err != nil {
		return nil, err
	}
	detail.Versions = versions
	return detail, nil
}

func (u *Usecase) Create(ctx context.Context, in CreateInput, userID uint64) (*BindingView, error) {
	if err := validateBindingKey(in.Key); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if len(name) > maxNameLen {
		return nil, fmt.Errorf("%w: binding name must be at most %d bytes", errs.ErrInvalid, maxNameLen)
	}
	if verr := model.ValidateDefinition(in.Draft, false); verr != nil {
		return nil, fmt.Errorf("%w: %w", errs.ErrInvalid, verr)
	}
	row := &model.Binding{
		Key:       in.Key,
		Name:      name,
		Enabled:   in.Enabled,
		Priority:  in.Priority,
		DraftJSON: string(in.Draft),
		CreatedBy: userID,
		UpdatedBy: userID,
	}
	if err := u.repo.CreateBinding(ctx, row); err != nil {
		return nil, err
	}
	return viewFromModel(row), nil
}

func (u *Usecase) Update(ctx context.Context, key string, in UpdateInput, userID uint64) (*BindingView, error) {
	existing, err := u.repo.GetBinding(ctx, key)
	if err != nil {
		return nil, err
	}

	name, enabled, priority := existing.Name, existing.Enabled, existing.Priority
	metaChanged := false
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if len(trimmed) > maxNameLen {
			return nil, fmt.Errorf("%w: binding name must be at most %d bytes", errs.ErrInvalid, maxNameLen)
		}
		if trimmed != existing.Name {
			name = trimmed
			metaChanged = true
		}
	}
	if in.Enabled != nil && *in.Enabled != existing.Enabled {
		enabled = *in.Enabled
		metaChanged = true
	}
	if in.Priority != nil && *in.Priority != existing.Priority {
		priority = *in.Priority
		metaChanged = true
	}

	draftPresent := len(bytes.TrimSpace(in.Draft)) > 0 && string(bytes.TrimSpace(in.Draft)) != "null"
	if draftPresent {
		if verr := model.ValidateDefinition(in.Draft, false); verr != nil {
			return nil, fmt.Errorf("%w: %w", errs.ErrInvalid, verr)
		}
	}

	if metaChanged {
		if err := u.repo.UpdateMeta(ctx, key, name, enabled, priority, userID); err != nil {
			return nil, err
		}
	}
	if draftPresent {
		if err := u.repo.UpdateDraft(ctx, key, string(in.Draft), userID); err != nil {
			return nil, err
		}
	}

	updated, err := u.repo.GetBinding(ctx, key)
	if err != nil {
		return nil, err
	}
	return viewFromModel(updated), nil
}

func (u *Usecase) Delete(ctx context.Context, key string) error {
	return u.repo.DeleteBinding(ctx, key)
}

func (u *Usecase) Publish(ctx context.Context, key string, userID uint64) (int, error) {
	existing, err := u.repo.GetBinding(ctx, key)
	if err != nil {
		return 0, err
	}
	if verr := model.ValidateDefinition([]byte(existing.DraftJSON), true); verr != nil {
		return 0, fmt.Errorf("%w: %w", errs.ErrInvalid, verr)
	}
	return u.repo.PublishBinding(ctx, key, existing.DraftJSON, userID)
}

func (u *Usecase) ListVersions(ctx context.Context, key string) ([]VersionView, error) {
	if _, err := u.repo.GetBinding(ctx, key); err != nil {
		return nil, err
	}
	rows, err := u.repo.ListVersions(ctx, key)
	if err != nil {
		return nil, err
	}
	out := make([]VersionView, 0, len(rows))
	for i := range rows {
		out = append(out, VersionView{
			Version:     rows[i].Version,
			PublishedBy: rows[i].PublishedBy,
			PublishedAt: rows[i].PublishedAt,
		})
	}
	return out, nil
}

func (u *Usecase) GetVersion(ctx context.Context, key string, version int) (*VersionView, error) {
	if version <= 0 {
		return nil, fmt.Errorf("%w: version must be a positive integer", errs.ErrInvalid)
	}
	if _, err := u.repo.GetBinding(ctx, key); err != nil {
		return nil, err
	}
	row, err := u.repo.GetVersion(ctx, key, version)
	if err != nil {
		return nil, err
	}
	return &VersionView{
		Version:     row.Version,
		PublishedBy: row.PublishedBy,
		PublishedAt: row.PublishedAt,
		Definition:  json.RawMessage(row.DefinitionJSON),
	}, nil
}

func (u *Usecase) Rollback(ctx context.Context, key string, version int, userID uint64) error {
	if version <= 0 {
		return fmt.Errorf("%w: version must be a positive integer", errs.ErrInvalid)
	}
	return u.repo.RollbackBinding(ctx, key, version, userID)
}

// Sync returns the full published binding snapshot for machine consumers.
// Only bindings with an active published version appear; disabled bindings
// stay in the snapshot with Enabled false so Morse can distinguish disabled
// from deleted, while unpublished drafts and deleted bindings never appear.
func (u *Usecase) Sync(ctx context.Context) (*SyncSnapshot, error) {
	meta, rows, active, err := u.repo.SyncRows(ctx)
	if err != nil {
		return nil, err
	}
	bindings := make([]SyncBinding, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		version, ok := active[row.Key]
		if !ok {
			return nil, fmt.Errorf("%w: active version %d for binding %q", errs.ErrNotFound, row.ActiveVersion, row.Key)
		}
		bindings = append(bindings, SyncBinding{
			Key:        row.Key,
			Name:       row.Name,
			Enabled:    row.Enabled,
			Priority:   row.Priority,
			Version:    row.ActiveVersion,
			Definition: json.RawMessage(version.DefinitionJSON),
		})
	}
	return &SyncSnapshot{
		Revision:    meta.Revision,
		Initialized: meta.Initialized,
		GeneratedAt: time.Now().UTC(),
		Bindings:    bindings,
	}, nil
}

// Preview forwards a draft definition and sample Alertmanager payload to
// Morse for dry-run mapping. It is read-only and never writes the store.
func (u *Usecase) Preview(ctx context.Context, definition, payload json.RawMessage) (json.RawMessage, error) {
	if !presentJSON(definition) || !json.Valid(definition) {
		return nil, fmt.Errorf("%w: binding definition is required and must be valid JSON", errs.ErrInvalid)
	}
	if !presentJSON(payload) || !json.Valid(payload) {
		return nil, fmt.Errorf("%w: alert payload is required and must be valid JSON", errs.ErrInvalid)
	}
	if u.forwarder == nil {
		return nil, ErrMorseNotConfigured
	}
	return u.forwarder.Preview(ctx, definition, payload)
}

// Capabilities forwards a read of the Morse binding capabilities (apps,
// templates, field types, timestamp actions).
func (u *Usecase) Capabilities(ctx context.Context) (json.RawMessage, error) {
	if u.forwarder == nil {
		return nil, ErrMorseNotConfigured
	}
	return u.forwarder.Capabilities(ctx)
}

var yidaFormUUIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// FormFields proxies the selectable field list of one Yida form.
func (u *Usecase) FormFields(ctx context.Context, formUUID string) (json.RawMessage, error) {
	formUUID = strings.TrimSpace(formUUID)
	if !yidaFormUUIDRE.MatchString(formUUID) {
		return nil, fmt.Errorf("%w: form_uuid contains unsupported characters", errs.ErrInvalid)
	}
	if u.yidaForms == nil {
		return nil, ErrYidaFormsNotConfigured
	}
	return u.yidaForms.FormFields(ctx, formUUID)
}

func presentJSON(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func viewFromModel(row *model.Binding) *BindingView {
	return &BindingView{
		Key:           row.Key,
		Name:          row.Name,
		Enabled:       row.Enabled,
		Priority:      row.Priority,
		ActiveVersion: row.ActiveVersion,
		UpdatedAt:     row.UpdatedAt,
	}
}
