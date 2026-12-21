package ciobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	federationbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/federation"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/ciobs"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

var (
	ErrCMDBUnavailable = errors.New("ciobs: cmdb unavailable")
	ErrUpstream        = errors.New("ciobs: prometheus upstream failure")
)

type Repo interface {
	List(ctx context.Context, provider string) ([]model.Link, error)
	ListByType(ctx context.Context, provider string, ciTypeID uint64) ([]model.Link, error)
	GetByID(ctx context.Context, id uint64) (*model.Link, error)
	Create(ctx context.Context, link *model.Link) error
	Update(ctx context.Context, link *model.Link) error
	DeleteByID(ctx context.Context, id uint64) error

	ListConnections(ctx context.Context, provider string) ([]model.Connection, error)
	GetConnection(ctx context.Context, id uint64) (*model.Connection, error)
	CreateConnection(ctx context.Context, conn *model.Connection) error
	UpdateConnection(ctx context.Context, conn *model.Connection) error
	DeleteConnection(ctx context.Context, id uint64) error
}

// CMDBReader reuses the federation projection: one adapter serves both.
type CMDBReader interface {
	GetInstance(ctx context.Context, id uint64) (*federationbiz.CMDBInstance, error)
}

type PromAlerts interface {
	Alerts(ctx context.Context) ([]promquery.Alert, error)
	Labels(ctx context.Context) ([]string, error)
}

// GlobalDashboardReader fetches dashboards from the platform's INTERNAL
// Grafana integration. External connections are read directly in the usecase.
type GlobalDashboardReader interface {
	FetchDashboardJSON(ctx context.Context, uid string) ([]byte, error)
}

// Condition matches one CI instance attribute against a literal value.
// All conditions on a link are ANDed; an empty list is the default link.
type Condition struct {
	Attribute string `json:"attribute"`
	Op        string `json:"op"`
	Value     string `json:"value"`
}

// VarMapping maps a Grafana dashboard variable to a CI attribute or to a
// fixed value. Exactly one of CIAttribute / Value is set.
type VarMapping struct {
	CIAttribute string `json:"ci_attribute,omitempty"`
	Value       string `json:"value,omitempty"`
	VarName     string `json:"var_name"`
}

// URLParam passes a native Grafana URL query parameter (for example
// theme, kiosk or refresh) from a CI attribute or a fixed value.
type URLParam struct {
	Name        string `json:"name"`
	CIAttribute string `json:"ci_attribute,omitempty"`
	Value       string `json:"value,omitempty"`
}

type LabelMapping struct {
	CIAttribute string `json:"ci_attribute"`
	PromLabel   string `json:"prom_label"`
}

type Matcher struct {
	Label string `json:"label"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

type LinkInput struct {
	Enabled       *bool          `json:"enabled"`
	Priority      *int           `json:"priority"`
	ConnectionID  uint64         `json:"connection_id"`
	DashboardUID  string         `json:"dashboard_uid"`
	DashboardSlug string         `json:"dashboard_slug"`
	OpenMode      string         `json:"open_mode"`
	Conditions    []Condition    `json:"conditions"`
	URLParams     []URLParam     `json:"url_params"`
	VarMapping    []VarMapping   `json:"var_mapping"`
	LabelMapping  []LabelMapping `json:"label_mapping"`
	ExtraMatchers []Matcher      `json:"extra_matchers"`
}

type LinkView struct {
	ID            uint64         `json:"id"`
	CITypeID      uint64         `json:"ci_type_id"`
	Provider      string         `json:"provider"`
	Enabled       bool           `json:"enabled"`
	Priority      int            `json:"priority"`
	ConnectionID  uint64         `json:"connection_id"`
	DashboardUID  string         `json:"dashboard_uid,omitempty"`
	DashboardSlug string         `json:"dashboard_slug,omitempty"`
	OpenMode      string         `json:"open_mode,omitempty"`
	Conditions    []Condition    `json:"conditions,omitempty"`
	URLParams     []URLParam     `json:"url_params,omitempty"`
	VarMapping    []VarMapping   `json:"var_mapping,omitempty"`
	LabelMapping  []LabelMapping `json:"label_mapping,omitempty"`
	ExtraMatchers []Matcher      `json:"extra_matchers,omitempty"`
}

type Linkage struct {
	Grafana    bool `json:"grafana"`
	Prometheus bool `json:"prometheus"`
}

type GrafanaResult struct {
	Configured bool              `json:"configured"`
	Reason     string            `json:"reason,omitempty"`
	Kind       string            `json:"kind,omitempty"`
	RootURL    string            `json:"root_url,omitempty"`
	UID        string            `json:"uid,omitempty"`
	Slug       string            `json:"slug,omitempty"`
	OpenMode   string            `json:"open_mode,omitempty"`
	Vars       map[string]string `json:"vars,omitempty"`
	Params     map[string]string `json:"params,omitempty"`
}

type PromAlertView struct {
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations,omitempty"`
	State       string            `json:"state"`
	ActiveAt    time.Time         `json:"active_at"`
	Value       string            `json:"value,omitempty"`
}

type PromResult struct {
	Configured bool              `json:"configured"`
	Reason     string            `json:"reason,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
	Alerts     []PromAlertView   `json:"alerts"`
	Total      int               `json:"total"`
}

type PreviewResult struct {
	ConditionMatched bool              `json:"condition_matched"`
	Vars             map[string]string `json:"vars,omitempty"`
	Params           map[string]string `json:"params,omitempty"`
	Labels           map[string]string `json:"labels,omitempty"`
	Matched          int               `json:"matched"`
	Reason           string            `json:"reason,omitempty"`
}

type Usecase struct {
	repo        Repo
	cmdb        CMDBReader
	prom        PromAlerts
	crypto      Crypto
	globalProbe GlobalProbe
	globalDash  GlobalDashboardReader
	toggles     PlatformToggles
	log         *slog.Logger
}

func NewUsecase(repo Repo, cmdb CMDBReader, prom PromAlerts, log *slog.Logger) *Usecase {
	if log == nil {
		log = slog.Default()
	}
	return &Usecase{repo: repo, cmdb: cmdb, prom: prom, log: log}
}

// SetCrypto wires credential encryption. Without it, external connections
// cannot be created (the API refuses rather than storing plaintext).
func (u *Usecase) SetCrypto(c Crypto) { u.crypto = c }

// SetGlobalProbe wires the platform's global Grafana/Prometheus health probes.
func (u *Usecase) SetGlobalProbe(p GlobalProbe) { u.globalProbe = p }

// SetGlobalDashboardReader wires the platform's INTERNAL Grafana dashboard
// reader used by the editor's variable-name suggestions.
func (u *Usecase) SetGlobalDashboardReader(r GlobalDashboardReader) { u.globalDash = r }

// SetPlatformToggles wires the persisted enable state of the internal
// (platform) connections. Without it the internal connection stays enabled.
func (u *Usecase) SetPlatformToggles(t PlatformToggles) { u.toggles = t }

func (u *Usecase) ListLinks(ctx context.Context, provider string) ([]LinkView, error) {
	if !validProvider(provider) {
		return nil, fmt.Errorf("%w: provider %q", errs.ErrInvalid, provider)
	}
	rows, err := u.repo.List(ctx, provider)
	if err != nil {
		return nil, err
	}
	out := make([]LinkView, 0, len(rows))
	for i := range rows {
		view, err := linkView(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

func (u *Usecase) SaveLink(ctx context.Context, provider string, ciTypeID uint64, in LinkInput) (*LinkView, error) {
	// Legacy upsert route: operates on the unconditional (default) link for
	// this type and leaves any conditioned links alone.
	if !validProvider(provider) {
		return nil, fmt.Errorf("%w: provider %q", errs.ErrInvalid, provider)
	}
	if ciTypeID == 0 {
		return nil, fmt.Errorf("%w: ci_type_id is required", errs.ErrInvalid)
	}
	rows, err := u.repo.ListByType(ctx, provider, ciTypeID)
	if err != nil {
		return nil, err
	}
	in.Conditions = nil
	for i := range rows {
		if !hasConditions(string(rows[i].ConditionsJSON)) {
			return u.updateLinkRow(ctx, &rows[i], in, true)
		}
	}
	return u.createLink(ctx, provider, ciTypeID, in)
}

// CreateLink appends a link (conditioned or default) to a CI type.
func (u *Usecase) CreateLink(ctx context.Context, provider string, ciTypeID uint64, in LinkInput) (*LinkView, error) {
	if !validProvider(provider) {
		return nil, fmt.Errorf("%w: provider %q", errs.ErrInvalid, provider)
	}
	if ciTypeID == 0 {
		return nil, fmt.Errorf("%w: ci_type_id is required", errs.ErrInvalid)
	}
	return u.createLink(ctx, provider, ciTypeID, in)
}

func (u *Usecase) createLink(ctx context.Context, provider string, ciTypeID uint64, in LinkInput) (*LinkView, error) {
	row, err := u.buildLink(ctx, provider, ciTypeID, nil, in, false)
	if err != nil {
		return nil, err
	}
	if !hasConditions(string(row.ConditionsJSON)) {
		if err := u.ensureNoOtherDefault(ctx, provider, ciTypeID, 0); err != nil {
			return nil, err
		}
	}
	if err := u.repo.Create(ctx, row); err != nil {
		return nil, err
	}
	view, err := linkView(row)
	if err != nil {
		return nil, err
	}
	return &view, nil
}

func (u *Usecase) UpdateLink(ctx context.Context, id uint64, in LinkInput) (*LinkView, error) {
	existing, err := u.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return u.updateLinkRow(ctx, existing, in, false)
}

func (u *Usecase) updateLinkRow(ctx context.Context, existing *model.Link, in LinkInput, forceUnconditional bool) (*LinkView, error) {
	row, err := u.buildLink(ctx, existing.Provider, existing.CITypeID, existing, in, forceUnconditional)
	if err != nil {
		return nil, err
	}
	if !hasConditions(string(row.ConditionsJSON)) {
		if err := u.ensureNoOtherDefault(ctx, existing.Provider, existing.CITypeID, existing.ID); err != nil {
			return nil, err
		}
	}
	row.ID = existing.ID
	if err := u.repo.Update(ctx, row); err != nil {
		return nil, err
	}
	view, err := linkView(row)
	if err != nil {
		return nil, err
	}
	return &view, nil
}

func (u *Usecase) ensureNoOtherDefault(ctx context.Context, provider string, ciTypeID, excludeID uint64) error {
	rows, err := u.repo.ListByType(ctx, provider, ciTypeID)
	if err != nil {
		return err
	}
	for i := range rows {
		if rows[i].ID == excludeID {
			continue
		}
		if !hasConditions(string(rows[i].ConditionsJSON)) {
			return fmt.Errorf("%w: only one default (unconditional) link is allowed per CI type", errs.ErrInvalid)
		}
	}
	return nil
}

// buildLink validates a LinkInput and assembles the row to persist.
func (u *Usecase) buildLink(ctx context.Context, provider string, ciTypeID uint64, existing *model.Link, in LinkInput, forceUnconditional bool) (*model.Link, error) {
	if !validProvider(provider) {
		return nil, fmt.Errorf("%w: provider %q", errs.ErrInvalid, provider)
	}
	if ciTypeID == 0 {
		return nil, fmt.Errorf("%w: ci_type_id is required", errs.ErrInvalid)
	}
	enabled := true
	if existing != nil {
		enabled = existing.Enabled
	}
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	priority := 100
	if existing != nil {
		priority = existing.Priority
	}
	if in.Priority != nil {
		priority = *in.Priority
	}
	openMode := strings.ToLower(strings.TrimSpace(in.OpenMode))
	if openMode == "" {
		openMode = model.OpenModeLink
	}
	if openMode != model.OpenModeLink && openMode != model.OpenModeEmbed {
		return nil, fmt.Errorf("%w: open_mode %q", errs.ErrInvalid, openMode)
	}
	conditions, err := normalizeConditions(in.Conditions)
	if err != nil {
		return nil, err
	}
	if forceUnconditional {
		conditions = nil
	}
	vars, err := normalizeVarMappings(in.VarMapping)
	if err != nil {
		return nil, err
	}
	urlParams, err := normalizeURLParams(in.URLParams)
	if err != nil {
		return nil, err
	}
	for _, mapping := range in.LabelMapping {
		if strings.TrimSpace(mapping.CIAttribute) == "" || strings.TrimSpace(mapping.PromLabel) == "" {
			return nil, fmt.Errorf("%w: label mapping needs an attribute and a Prometheus label", errs.ErrInvalid)
		}
	}
	for _, matcher := range in.ExtraMatchers {
		if strings.TrimSpace(matcher.Label) == "" || strings.TrimSpace(matcher.Value) == "" {
			return nil, fmt.Errorf("%w: extra matcher needs a label and a value", errs.ErrInvalid)
		}
		if err := validOp(matcher.Op); err != nil {
			return nil, err
		}
	}
	if provider == model.ProviderGrafana && strings.TrimSpace(in.DashboardUID) == "" {
		return nil, fmt.Errorf("%w: dashboard_uid is required for Grafana", errs.ErrInvalid)
	}
	if provider == model.ProviderPrometheus && len(in.LabelMapping) == 0 && len(in.ExtraMatchers) == 0 {
		return nil, fmt.Errorf("%w: a Prometheus link needs at least one label mapping or matcher", errs.ErrInvalid)
	}
	if err := u.validateLinkConnection(ctx, provider, in.ConnectionID); err != nil {
		return nil, err
	}
	row := &model.Link{
		CITypeID: ciTypeID, Provider: provider, Enabled: enabled, Priority: priority,
		ConnectionID: in.ConnectionID,
		DashboardUID: strings.TrimSpace(in.DashboardUID), DashboardSlug: strings.TrimSpace(in.DashboardSlug),
		OpenMode: openMode,
	}
	rawConditions, err := marshal(conditions)
	if err != nil {
		return nil, err
	}
	row.ConditionsJSON = model.JSONText(rawConditions)
	rawURLParams, err := marshal(urlParams)
	if err != nil {
		return nil, err
	}
	row.URLParamsJSON = model.JSONText(rawURLParams)
	if row.VarMappingJSON, err = marshal(vars); err != nil {
		return nil, err
	}
	if row.LabelMappingJSON, err = marshal(in.LabelMapping); err != nil {
		return nil, err
	}
	if row.ExtraMatchersJSON, err = marshal(in.ExtraMatchers); err != nil {
		return nil, err
	}
	return row, nil
}

func (u *Usecase) validateLinkConnection(ctx context.Context, provider string, connectionID uint64) error {
	if connectionID > 0 {
		conn, err := u.repo.GetConnection(ctx, connectionID)
		if err != nil {
			return err
		}
		if conn.Provider != provider || !conn.Enabled {
			return fmt.Errorf("%w: connection %d is not an enabled %s connection", errs.ErrInvalid, connectionID, provider)
		}
		return nil
	}
	internalOn, err := u.internalEnabled(ctx, provider)
	if err != nil {
		return err
	}
	if !internalOn {
		return fmt.Errorf("%w: the platform %s connection is disabled", errs.ErrConflict, provider)
	}
	return nil
}

func normalizeConditions(in []Condition) ([]Condition, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]Condition, 0, len(in))
	for _, condition := range in {
		attribute := strings.TrimSpace(condition.Attribute)
		op := strings.ToLower(strings.TrimSpace(condition.Op))
		if op == "" {
			op = "eq"
		}
		value := strings.TrimSpace(condition.Value)
		if attribute == "" || value == "" {
			return nil, fmt.Errorf("%w: condition needs an attribute and a value", errs.ErrInvalid)
		}
		if err := validOp(op); err != nil {
			return nil, err
		}
		if op == "regex" {
			if _, err := regexp.Compile(value); err != nil {
				return nil, fmt.Errorf("%w: condition regex %q: %v", errs.ErrInvalid, value, err)
			}
		}
		out = append(out, Condition{Attribute: attribute, Op: op, Value: value})
	}
	return out, nil
}

func normalizeVarMappings(in []VarMapping) ([]VarMapping, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]VarMapping, 0, len(in))
	for _, mapping := range in {
		attribute := strings.TrimSpace(mapping.CIAttribute)
		value := strings.TrimSpace(mapping.Value)
		name := strings.TrimSpace(mapping.VarName)
		if name == "" {
			return nil, fmt.Errorf("%w: var mapping needs a variable name", errs.ErrInvalid)
		}
		if (attribute == "") == (value == "") {
			return nil, fmt.Errorf("%w: var mapping needs either a CI attribute or a fixed value", errs.ErrInvalid)
		}
		out = append(out, VarMapping{CIAttribute: attribute, Value: value, VarName: name})
	}
	return out, nil
}

func normalizeURLParams(in []URLParam) ([]URLParam, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]URLParam, 0, len(in))
	for _, param := range in {
		name := strings.TrimSpace(param.Name)
		attribute := strings.TrimSpace(param.CIAttribute)
		value := strings.TrimSpace(param.Value)
		if name == "" {
			return nil, fmt.Errorf("%w: URL parameter needs a name", errs.ErrInvalid)
		}
		if (attribute == "") == (value == "") {
			return nil, fmt.Errorf("%w: URL parameter %q needs either a CI attribute or a fixed value", errs.ErrInvalid, name)
		}
		out = append(out, URLParam{Name: name, CIAttribute: attribute, Value: value})
	}
	return out, nil
}

func (u *Usecase) DeleteLink(ctx context.Context, provider string, ciTypeID uint64) error {
	// Legacy delete: removes the default (unconditional) link for the type.
	if !validProvider(provider) {
		return fmt.Errorf("%w: provider %q", errs.ErrInvalid, provider)
	}
	rows, err := u.repo.ListByType(ctx, provider, ciTypeID)
	if err != nil {
		return err
	}
	for i := range rows {
		if !hasConditions(string(rows[i].ConditionsJSON)) {
			return u.repo.DeleteByID(ctx, rows[i].ID)
		}
	}
	return fmt.Errorf("%w: %s default link for ci type %d", errs.ErrNotFound, provider, ciTypeID)
}

// DeleteLinkByID deletes one link regardless of whether it is conditioned.
func (u *Usecase) DeleteLinkByID(ctx context.Context, id uint64) error {
	return u.repo.DeleteByID(ctx, id)
}

// Linkage reports whether the CMDB drawer should show the monitoring tab.
func (u *Usecase) Linkage(ctx context.Context, ciTypeID uint64) (*Linkage, error) {
	out := &Linkage{}
	for _, provider := range []string{model.ProviderGrafana, model.ProviderPrometheus} {
		rows, err := u.repo.ListByType(ctx, provider, ciTypeID)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			if !rows[i].Enabled {
				continue
			}
			if provider == model.ProviderGrafana {
				out.Grafana = true
			} else {
				out.Prometheus = true
			}
			break
		}
	}
	return out, nil
}

func (u *Usecase) GrafanaForCI(ctx context.Context, ciID uint64) (*GrafanaResult, error) {
	ci, reason, err := u.resolveCI(ctx, ciID)
	if err != nil {
		return nil, err
	}
	if ci == nil {
		return &GrafanaResult{Configured: false, Reason: reason}, nil
	}
	rows, err := u.repo.ListByType(ctx, model.ProviderGrafana, ci.TypeID)
	if err != nil {
		return nil, err
	}
	row, hadEnabled, err := selectMatchingLink(rows, ci.Values)
	if err != nil {
		return nil, err
	}
	if row == nil {
		reason := "not_configured"
		if hadEnabled {
			reason = "no_matching_link"
		}
		return &GrafanaResult{Configured: false, Reason: reason}, nil
	}
	if row.ConnectionID == 0 {
		internalOn, err := u.internalEnabled(ctx, model.ProviderGrafana)
		if err != nil {
			return nil, err
		}
		if !internalOn {
			return &GrafanaResult{Configured: false, Reason: reasonConnectionDisabled}, nil
		}
	}
	mappings, err := unmarshal[VarMapping](row.VarMappingJSON)
	if err != nil {
		return nil, err
	}
	urlParams, err := unmarshal[URLParam](string(row.URLParamsJSON))
	if err != nil {
		return nil, err
	}
	rootURL := ""
	kind := model.ConnectionKindInternal
	if row.ConnectionID > 0 {
		conn, err := u.resolveConnection(ctx, model.ProviderGrafana, row.ConnectionID)
		if err != nil {
			return nil, err
		}
		rootURL = conn.BaseURL
		kind = model.ConnectionKindExternal
	}
	return &GrafanaResult{
		Configured: true, Kind: kind, RootURL: rootURL,
		UID: row.DashboardUID, Slug: row.DashboardSlug,
		OpenMode: row.OpenMode, Vars: varsFrom(ci, mappings),
		Params: urlParamsFrom(ci, urlParams),
	}, nil
}

func (u *Usecase) PromAlertsForCI(ctx context.Context, ciID uint64) (*PromResult, error) {
	ci, reason, err := u.resolveCI(ctx, ciID)
	if err != nil {
		return nil, err
	}
	if ci == nil {
		return &PromResult{Configured: false, Reason: reason, Alerts: []PromAlertView{}}, nil
	}
	rows, err := u.repo.ListByType(ctx, model.ProviderPrometheus, ci.TypeID)
	if err != nil {
		return nil, err
	}
	row, hadEnabled, err := selectMatchingLink(rows, ci.Values)
	if err != nil {
		return nil, err
	}
	if row == nil {
		reason := "not_configured"
		if hadEnabled {
			reason = "no_matching_link"
		}
		return &PromResult{Configured: false, Reason: reason, Alerts: []PromAlertView{}}, nil
	}
	if row.ConnectionID == 0 {
		internalOn, err := u.internalEnabled(ctx, model.ProviderPrometheus)
		if err != nil {
			return nil, err
		}
		if !internalOn {
			return &PromResult{Configured: false, Reason: reasonConnectionDisabled, Alerts: []PromAlertView{}}, nil
		}
	}
	labelMappings, err := unmarshal[LabelMapping](row.LabelMappingJSON)
	if err != nil {
		return nil, err
	}
	extra, err := unmarshal[Matcher](row.ExtraMatchersJSON)
	if err != nil {
		return nil, err
	}
	labels := labelsFrom(ci, labelMappings)
	matchers := append(matchersFromLabels(labels), extra...)
	if len(matchers) == 0 {
		return &PromResult{Configured: true, Reason: "no_ci_value", Alerts: []PromAlertView{}}, nil
	}
	var alerts []promquery.Alert
	if row.ConnectionID > 0 {
		conn, connErr := u.resolveConnection(ctx, model.ProviderPrometheus, row.ConnectionID)
		if connErr != nil {
			return nil, connErr
		}
		alerts, err = u.promAlertsForConnection(ctx, conn)
	} else {
		if u.prom == nil {
			return &PromResult{Configured: false, Reason: "prometheus_unavailable", Alerts: []PromAlertView{}}, nil
		}
		alerts, err = u.prom.Alerts(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	out := make([]PromAlertView, 0, len(alerts))
	for _, alert := range alerts {
		if matches(alert.Labels, matchers) {
			out = append(out, PromAlertView{
				Labels: alert.Labels, Annotations: alert.Annotations,
				State: alert.State, ActiveAt: alert.ActiveAt, Value: alert.Value,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ActiveAt.After(out[j].ActiveAt) })
	total := len(out)
	if len(out) > 100 {
		out = out[:100]
	}
	return &PromResult{Configured: true, Labels: labels, Alerts: out, Total: total}, nil
}

func (u *Usecase) PreviewLink(ctx context.Context, provider string, ciID uint64, in LinkInput) (*PreviewResult, error) {
	if !validProvider(provider) {
		return nil, fmt.Errorf("%w: provider %q", errs.ErrInvalid, provider)
	}
	if in.ConnectionID == 0 {
		internalOn, err := u.internalEnabled(ctx, provider)
		if err != nil {
			return nil, err
		}
		if !internalOn {
			return &PreviewResult{Reason: reasonConnectionDisabled}, nil
		}
	}
	ci, reason, err := u.resolveCI(ctx, ciID)
	if err != nil {
		return nil, err
	}
	if ci == nil {
		return &PreviewResult{Reason: reason}, nil
	}
	if !conditionsMatch(ci.Values, in.Conditions) {
		return &PreviewResult{Reason: "condition_not_matched"}, nil
	}
	if provider == model.ProviderGrafana {
		return &PreviewResult{
			ConditionMatched: true,
			Vars:             varsFrom(ci, in.VarMapping),
			Params:           urlParamsFrom(ci, in.URLParams),
		}, nil
	}
	labels := labelsFrom(ci, in.LabelMapping)
	matchers := append(matchersFromLabels(labels), in.ExtraMatchers...)
	out := &PreviewResult{ConditionMatched: true, Labels: labels}
	if len(matchers) == 0 {
		out.Reason = "no_ci_value"
		return out, nil
	}
	var alerts []promquery.Alert
	if in.ConnectionID > 0 {
		conn, connErr := u.resolveConnection(ctx, model.ProviderPrometheus, in.ConnectionID)
		if connErr != nil {
			return nil, connErr
		}
		alerts, err = u.promAlertsForConnection(ctx, conn)
	} else if u.prom == nil {
		out.Reason = "prometheus_unavailable"
		return out, nil
	} else {
		alerts, err = u.prom.Alerts(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	for _, alert := range alerts {
		if matches(alert.Labels, matchers) {
			out.Matched++
		}
	}
	return out, nil
}

func (u *Usecase) resolveCI(ctx context.Context, ciID uint64) (*federationbiz.CMDBInstance, string, error) {
	if u.cmdb == nil {
		return nil, "cmdb_unavailable", nil
	}
	ci, err := u.cmdb.GetInstance(ctx, ciID)
	if err != nil {
		return nil, "", err
	}
	if ci == nil {
		return nil, "cmdb_unavailable", nil
	}
	return ci, "", nil
}

func validProvider(provider string) bool {
	return provider == model.ProviderGrafana || provider == model.ProviderPrometheus
}

func validOp(op string) error {
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "", "eq", "ne":
		return nil
	case "regex":
		return nil
	default:
		return fmt.Errorf("%w: matcher op %q", errs.ErrInvalid, op)
	}
}

func varsFrom(ci *federationbiz.CMDBInstance, mappings []VarMapping) map[string]string {
	out := map[string]string{}
	for _, mapping := range mappings {
		if fixed := strings.TrimSpace(mapping.Value); fixed != "" {
			out[mapping.VarName] = fixed
			continue
		}
		value, ok := flatten(ci.Values[mapping.CIAttribute])
		if ok {
			out[mapping.VarName] = value
		}
	}
	return out
}

func urlParamsFrom(ci *federationbiz.CMDBInstance, params []URLParam) map[string]string {
	out := map[string]string{}
	for _, param := range params {
		if fixed := strings.TrimSpace(param.Value); fixed != "" {
			out[param.Name] = fixed
			continue
		}
		value, ok := flatten(ci.Values[param.CIAttribute])
		if ok {
			out[param.Name] = value
		}
	}
	return out
}

func labelsFrom(ci *federationbiz.CMDBInstance, mappings []LabelMapping) map[string]string {
	out := map[string]string{}
	for _, mapping := range mappings {
		value, ok := flatten(ci.Values[mapping.CIAttribute])
		if ok {
			out[mapping.PromLabel] = value
		}
	}
	return out
}

func matchersFromLabels(labels map[string]string) []Matcher {
	out := make([]Matcher, 0, len(labels))
	for label, value := range labels {
		out = append(out, Matcher{Label: label, Op: "eq", Value: value})
	}
	return out
}

func matches(labels map[string]string, matchers []Matcher) bool {
	for _, matcher := range matchers {
		value, ok := labels[matcher.Label]
		switch strings.ToLower(strings.TrimSpace(matcher.Op)) {
		case "", "eq":
			if !ok || value != matcher.Value {
				return false
			}
		case "ne":
			if ok && value == matcher.Value {
				return false
			}
		case "regex":
			re, err := regexp.Compile(matcher.Value)
			if err != nil || !re.MatchString(value) {
				return false
			}
		}
	}
	return true
}

func flatten(raw any) (string, bool) {
	switch value := raw.(type) {
	case nil:
		return "", false
	case string:
		value = strings.TrimSpace(value)
		return value, value != ""
	case []string:
		return strings.Join(value, ","), len(value) > 0
	case []any:
		parts := make([]string, 0, len(value))
		for _, item := range value {
			if item != nil {
				if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, ","), len(parts) > 0
	default:
		text := strings.TrimSpace(fmt.Sprint(value))
		return text, text != ""
	}
}

func linkView(row *model.Link) (LinkView, error) {
	conditions, err := unmarshal[Condition](string(row.ConditionsJSON))
	if err != nil {
		return LinkView{}, err
	}
	urlParams, err := unmarshal[URLParam](string(row.URLParamsJSON))
	if err != nil {
		return LinkView{}, err
	}
	vars, err := unmarshal[VarMapping](row.VarMappingJSON)
	if err != nil {
		return LinkView{}, err
	}
	labels, err := unmarshal[LabelMapping](row.LabelMappingJSON)
	if err != nil {
		return LinkView{}, err
	}
	extra, err := unmarshal[Matcher](row.ExtraMatchersJSON)
	if err != nil {
		return LinkView{}, err
	}
	return LinkView{
		ID: row.ID, CITypeID: row.CITypeID, Provider: row.Provider, Enabled: row.Enabled,
		Priority: row.Priority, ConnectionID: row.ConnectionID,
		DashboardUID: row.DashboardUID, DashboardSlug: row.DashboardSlug, OpenMode: row.OpenMode,
		Conditions: conditions, URLParams: urlParams, VarMapping: vars, LabelMapping: labels, ExtraMatchers: extra,
	}, nil
}

// hasConditions reports whether a stored conditions_json carries at least
// one condition. Empty, "[]" and "null" all mean the default link.
func hasConditions(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return trimmed != "" && trimmed != "[]" && trimmed != "null"
}

// selectMatchingLink picks the first enabled link whose conditions match the
// CI instance. Conditional links are ordered by (priority asc, id asc) and
// unconditional links always come last. hadEnabled tells the caller whether
// any enabled link existed at all, to distinguish "no match" from
// "not configured".
func selectMatchingLink(rows []model.Link, values map[string]any) (*model.Link, bool, error) {
	type candidate struct {
		row        model.Link
		conditions []Condition
	}
	enabled := make([]candidate, 0, len(rows))
	hadEnabled := false
	for i := range rows {
		row := rows[i]
		if !row.Enabled {
			continue
		}
		hadEnabled = true
		conditions, err := unmarshal[Condition](string(row.ConditionsJSON))
		if err != nil {
			return nil, hadEnabled, err
		}
		enabled = append(enabled, candidate{row: row, conditions: conditions})
	}
	sort.SliceStable(enabled, func(i, j int) bool {
		ci, cj := len(enabled[i].conditions) > 0, len(enabled[j].conditions) > 0
		if ci != cj {
			return ci
		}
		if enabled[i].row.Priority != enabled[j].row.Priority {
			return enabled[i].row.Priority < enabled[j].row.Priority
		}
		return enabled[i].row.ID < enabled[j].row.ID
	})
	for _, candidate := range enabled {
		if conditionsMatch(values, candidate.conditions) {
			row := candidate.row
			return &row, true, nil
		}
	}
	return nil, hadEnabled, nil
}

// conditionsMatch ANDs every condition over the CI instance's attributes.
// A missing or empty attribute fails every operator, including ne and regex.
func conditionsMatch(values map[string]any, conditions []Condition) bool {
	for _, condition := range conditions {
		raw, ok := values[condition.Attribute]
		if !ok {
			return false
		}
		text, ok := flatten(raw)
		if !ok {
			return false
		}
		switch strings.ToLower(strings.TrimSpace(condition.Op)) {
		case "", "eq":
			if text != condition.Value {
				return false
			}
		case "ne":
			if text == condition.Value {
				return false
			}
		case "regex":
			re, err := regexp.Compile(condition.Value)
			if err != nil || !re.MatchString(text) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func marshal[T any](value []T) (string, error) {
	if value == nil {
		return "[]", nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("%w: encode mapping: %v", errs.ErrInvalid, err)
	}
	return string(raw), nil
}

func unmarshal[T any](raw string) ([]T, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []T
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("ciobs: decode stored mapping: %w", err)
	}
	return out, nil
}
