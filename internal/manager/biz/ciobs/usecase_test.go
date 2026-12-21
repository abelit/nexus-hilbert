package ciobs_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	ciobsbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/ciobs"
	federationbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/federation"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/ciobs"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

type fakeCrypto struct{ weak bool }

func (f fakeCrypto) Encrypt(plain string) (string, error) {
	return "enc:" + base64.StdEncoding.EncodeToString([]byte(plain)), nil
}
func (f fakeCrypto) Decrypt(cipher string) (string, error) {
	if !strings.HasPrefix(cipher, "enc:") {
		return "", errors.New("bad cipher")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(cipher, "enc:"))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
func (f fakeCrypto) Weak() bool { return f.weak }

type fakeRepo struct {
	links      map[uint64]model.Link
	conns      map[uint64]model.Connection
	nextLinkID uint64
	nextID     uint64
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{links: map[uint64]model.Link{}, conns: map[uint64]model.Connection{}, nextLinkID: 1, nextID: 1}
}

func (f *fakeRepo) List(_ context.Context, provider string) ([]model.Link, error) {
	out := []model.Link{}
	for _, link := range f.links {
		if link.Provider == provider {
			out = append(out, link)
		}
	}
	return out, nil
}

func (f *fakeRepo) ListByType(_ context.Context, provider string, ciTypeID uint64) ([]model.Link, error) {
	out := []model.Link{}
	for _, link := range f.links {
		if link.Provider == provider && link.CITypeID == ciTypeID {
			out = append(out, link)
		}
	}
	return out, nil
}

func (f *fakeRepo) GetByID(_ context.Context, id uint64) (*model.Link, error) {
	link, ok := f.links[id]
	if !ok {
		return nil, fmt.Errorf("%w: link %d", errs.ErrNotFound, id)
	}
	return &link, nil
}

func (f *fakeRepo) Create(_ context.Context, link *model.Link) error {
	link.ID = f.nextLinkID
	f.nextLinkID++
	f.links[link.ID] = *link
	return nil
}

func (f *fakeRepo) Update(_ context.Context, link *model.Link) error {
	if _, ok := f.links[link.ID]; !ok {
		return fmt.Errorf("%w: link %d", errs.ErrNotFound, link.ID)
	}
	f.links[link.ID] = *link
	return nil
}

func (f *fakeRepo) DeleteByID(_ context.Context, id uint64) error {
	if _, ok := f.links[id]; !ok {
		return fmt.Errorf("%w: link %d", errs.ErrNotFound, id)
	}
	delete(f.links, id)
	return nil
}

func (f *fakeRepo) ListConnections(_ context.Context, provider string) ([]model.Connection, error) {
	out := []model.Connection{}
	for _, conn := range f.conns {
		if conn.Provider == provider {
			out = append(out, conn)
		}
	}
	return out, nil
}

func (f *fakeRepo) GetConnection(_ context.Context, id uint64) (*model.Connection, error) {
	conn, ok := f.conns[id]
	if !ok {
		return nil, fmt.Errorf("%w: connection", errs.ErrNotFound)
	}
	return &conn, nil
}

func (f *fakeRepo) CreateConnection(_ context.Context, conn *model.Connection) error {
	conn.ID = f.nextID
	f.nextID++
	f.conns[conn.ID] = *conn
	return nil
}

func (f *fakeRepo) UpdateConnection(_ context.Context, conn *model.Connection) error {
	if _, ok := f.conns[conn.ID]; !ok {
		return fmt.Errorf("%w: connection", errs.ErrNotFound)
	}
	f.conns[conn.ID] = *conn
	return nil
}

func (f *fakeRepo) DeleteConnection(_ context.Context, id uint64) error {
	for _, link := range f.links {
		if link.ConnectionID == id {
			return fmt.Errorf("%w: connection referenced", errs.ErrConflict)
		}
	}
	if _, ok := f.conns[id]; !ok {
		return fmt.Errorf("%w: connection", errs.ErrNotFound)
	}
	delete(f.conns, id)
	return nil
}

type fakeCMDB struct {
	instance *federationbiz.CMDBInstance
}

func (f fakeCMDB) GetInstance(context.Context, uint64) (*federationbiz.CMDBInstance, error) {
	return f.instance, nil
}

type fakeProm struct {
	alerts    []promquery.Alert
	err       error
	labels    []string
	labelsErr error
}

func (f fakeProm) Alerts(context.Context) ([]promquery.Alert, error) {
	return f.alerts, f.err
}

func (f fakeProm) Labels(context.Context) ([]string, error) {
	return f.labels, f.labelsErr
}

func newUsecase(t *testing.T, cmdb *federationbiz.CMDBInstance, prom ciobsbiz.PromAlerts) (*ciobsbiz.Usecase, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	var reader ciobsbiz.CMDBReader
	if cmdb != nil {
		reader = fakeCMDB{instance: cmdb}
	}
	return ciobsbiz.NewUsecase(repo, reader, prom, slog.New(slog.NewTextHandler(io.Discard, nil))), repo
}

func TestSaveLinkAndList(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	ctx := context.Background()
	enabled := true
	view, err := uc.SaveLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		Enabled: &enabled, DashboardUID: "server-detail", DashboardSlug: "server-detail",
		VarMapping: []ciobsbiz.VarMapping{{CIAttribute: "hostname", VarName: "device_id"}},
	})
	if err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	if view.CITypeID != 3 || view.DashboardUID != "server-detail" || !view.Enabled {
		t.Fatalf("view = %+v", view)
	}
	rows, err := uc.ListLinks(ctx, model.ProviderGrafana)
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListLinks = %+v, %v", rows, err)
	}
	if _, err := uc.SaveLink(ctx, model.ProviderGrafana, 4, ciobsbiz.LinkInput{}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("missing uid err = %v", err)
	}
	if _, err := uc.SaveLink(ctx, model.ProviderPrometheus, 4, ciobsbiz.LinkInput{}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty prom link err = %v", err)
	}
}

func TestGrafanaForCI(t *testing.T) {
	ci := &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1"}}
	uc, _ := newUsecase(t, ci, nil)
	ctx := context.Background()
	if _, err := uc.SaveLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "dash", DashboardSlug: "detail",
		VarMapping: []ciobsbiz.VarMapping{{CIAttribute: "hostname", VarName: "device_id"}},
	}); err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	got, err := uc.GrafanaForCI(ctx, 7)
	if err != nil {
		t.Fatalf("GrafanaForCI: %v", err)
	}
	if !got.Configured || got.UID != "dash" || got.Vars["device_id"] != "web-1" {
		t.Fatalf("got = %+v", got)
	}
	missingUC, _ := newUsecase(t, &federationbiz.CMDBInstance{ID: 8, TypeID: 4, Values: map[string]any{}}, nil)
	missing, err := missingUC.GrafanaForCI(ctx, 8)
	if err != nil || missing.Configured || missing.Reason != "not_configured" {
		t.Fatalf("missing = %+v, %v", missing, err)
	}
}

func TestPromAlertsForCIFilters(t *testing.T) {
	ci := &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1"}}
	prom := fakeProm{alerts: []promquery.Alert{
		{Labels: map[string]string{"host": "web-1", "severity": "critical"}, State: "firing"},
		{Labels: map[string]string{"host": "web-1", "severity": "warning"}, State: "firing"},
		{Labels: map[string]string{"host": "web-2", "severity": "critical"}, State: "firing"},
	}}
	uc, _ := newUsecase(t, ci, prom)
	ctx := context.Background()
	if _, err := uc.SaveLink(ctx, model.ProviderPrometheus, 3, ciobsbiz.LinkInput{
		LabelMapping:  []ciobsbiz.LabelMapping{{CIAttribute: "hostname", PromLabel: "host"}},
		ExtraMatchers: []ciobsbiz.Matcher{{Label: "severity", Op: "eq", Value: "critical"}},
	}); err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	got, err := uc.PromAlertsForCI(ctx, 7)
	if err != nil {
		t.Fatalf("PromAlertsForCI: %v", err)
	}
	if !got.Configured || got.Total != 1 || len(got.Alerts) != 1 {
		t.Fatalf("got = %+v", got)
	}
	if got.Labels["host"] != "web-1" {
		t.Fatalf("labels = %+v", got.Labels)
	}
}

func TestPromAlertsNoCIValueAndNoProm(t *testing.T) {
	ci := &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{}}
	uc, _ := newUsecase(t, ci, nil)
	ctx := context.Background()
	if _, err := uc.SaveLink(ctx, model.ProviderPrometheus, 3, ciobsbiz.LinkInput{
		LabelMapping: []ciobsbiz.LabelMapping{{CIAttribute: "hostname", PromLabel: "host"}},
	}); err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	got, err := uc.PromAlertsForCI(ctx, 7)
	if err != nil || got.Reason != "no_ci_value" {
		t.Fatalf("no value = %+v, %v", got, err)
	}

	ci.Values["hostname"] = "web-1"
	got, err = uc.PromAlertsForCI(ctx, 7)
	if err != nil || got.Reason != "prometheus_unavailable" {
		t.Fatalf("no prom = %+v, %v", got, err)
	}
}

func TestLinkageAndCMDBUnavailable(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	if _, err := uc.SaveLink(context.Background(), model.ProviderGrafana, 3, ciobsbiz.LinkInput{DashboardUID: "d"}); err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	linkage, err := uc.Linkage(context.Background(), 3)
	if err != nil || !linkage.Grafana || linkage.Prometheus {
		t.Fatalf("linkage = %+v, %v", linkage, err)
	}
	got, err := uc.GrafanaForCI(context.Background(), 7)
	if err != nil || got.Reason != "cmdb_unavailable" {
		t.Fatalf("grafana = %+v, %v", got, err)
	}
	alerts, err := uc.PromAlertsForCI(context.Background(), 7)
	if err != nil || alerts.Reason != "cmdb_unavailable" {
		t.Fatalf("alerts = %+v, %v", alerts, err)
	}
}

func TestListConnectionsIncludesInternal(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	rows, err := uc.ListConnections(context.Background(), model.ProviderGrafana)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if rows[0].ID != 0 || rows[0].Kind != model.ConnectionKindInternal || !rows[0].Enabled {
		t.Fatalf("internal = %+v", rows[0])
	}
}

type failingProbe struct{ err error }

func (f failingProbe) ProbeGrafana(context.Context) error { return f.err }
func (f failingProbe) ProbeProm(context.Context) error    { return f.err }

func TestConnectionsHealthInternalPointsAtIntegrations(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	uc.SetGlobalProbe(failingProbe{err: errors.New("grafana: sa_token / api_key empty")})
	rows, err := uc.ConnectionsHealth(context.Background(), model.ProviderGrafana)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if rows[0].OK {
		t.Fatalf("internal connection reported healthy")
	}
	if !strings.Contains(rows[0].Error, "sa_token / api_key empty") {
		t.Fatalf("probe error lost: %q", rows[0].Error)
	}
	if !strings.Contains(rows[0].Error, "Settings → Integrations") {
		t.Fatalf("error does not point at the global integration: %q", rows[0].Error)
	}
}

type fakeToggles struct {
	values map[string]string
	sets   []string
}

func (f *fakeToggles) Get(_ context.Context, category, key string) (string, bool, error) {
	value, ok := f.values[category+"/"+key]
	return value, ok, nil
}

func (f *fakeToggles) Set(_ context.Context, category, key, value string, _ bool) error {
	if f.values == nil {
		f.values = map[string]string{}
	}
	f.values[category+"/"+key] = value
	f.sets = append(f.sets, category+"/"+key+"="+value)
	return nil
}

type countingProbe struct{ calls int }

func (p *countingProbe) ProbeGrafana(context.Context) error { p.calls++; return nil }
func (p *countingProbe) ProbeProm(context.Context) error    { p.calls++; return nil }

func TestInternalConnectionCanBeDisabled(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	toggles := &fakeToggles{values: map[string]string{}}
	uc.SetPlatformToggles(toggles)

	rows, err := uc.ListConnections(context.Background(), model.ProviderGrafana)
	if err != nil || len(rows) != 1 || !rows[0].Enabled {
		t.Fatalf("initial rows = %+v, %v", rows, err)
	}

	view, err := uc.SetInternalEnabled(context.Background(), model.ProviderGrafana, false)
	if err != nil {
		t.Fatalf("SetInternalEnabled: %v", err)
	}
	if view.Enabled {
		t.Fatalf("view = %+v", view)
	}
	if toggles.values["ci_monitoring/grafana_internal_enabled"] != "false" {
		t.Fatalf("stored = %+v", toggles.values)
	}

	rows, err = uc.ListConnections(context.Background(), model.ProviderGrafana)
	if err != nil || len(rows) != 1 || rows[0].Enabled {
		t.Fatalf("after disable = %+v, %v", rows, err)
	}
}

func TestGrafanaForCIReportsDisabledPlatformConnection(t *testing.T) {
	uc, _ := newUsecase(t, &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1"}}, nil)
	toggles := &fakeToggles{values: map[string]string{}}
	uc.SetPlatformToggles(toggles)
	if _, err := uc.SaveLink(context.Background(), model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		VarMapping:   []ciobsbiz.VarMapping{{CIAttribute: "hostname", VarName: "device_id"}},
	}); err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	if _, err := uc.SetInternalEnabled(context.Background(), model.ProviderGrafana, false); err != nil {
		t.Fatalf("SetInternalEnabled: %v", err)
	}
	got, err := uc.GrafanaForCI(context.Background(), 7)
	if err != nil {
		t.Fatalf("GrafanaForCI: %v", err)
	}
	if got.Configured || got.Reason != "connection_disabled" {
		t.Fatalf("got = %+v", got)
	}
}

func TestPromAlertsForCIReportsDisabledPlatformConnection(t *testing.T) {
	uc, _ := newUsecase(t, &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1"}}, fakeProm{})
	toggles := &fakeToggles{values: map[string]string{}}
	uc.SetPlatformToggles(toggles)
	if _, err := uc.SaveLink(context.Background(), model.ProviderPrometheus, 3, ciobsbiz.LinkInput{
		LabelMapping: []ciobsbiz.LabelMapping{{CIAttribute: "hostname", PromLabel: "host"}},
	}); err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	if _, err := uc.SetInternalEnabled(context.Background(), model.ProviderPrometheus, false); err != nil {
		t.Fatalf("SetInternalEnabled: %v", err)
	}
	got, err := uc.PromAlertsForCI(context.Background(), 7)
	if err != nil {
		t.Fatalf("PromAlertsForCI: %v", err)
	}
	if got.Configured || got.Reason != "connection_disabled" {
		t.Fatalf("got = %+v", got)
	}
}

func TestSaveLinkRejectsDisabledPlatformConnection(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	uc.SetPlatformToggles(&fakeToggles{values: map[string]string{"ci_monitoring/grafana_internal_enabled": "false"}})
	_, err := uc.SaveLink(context.Background(), model.ProviderGrafana, 3, ciobsbiz.LinkInput{DashboardUID: "dash"})
	if !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("err = %v", err)
	}
}

func TestConnectionsHealthSkipsDisabledPlatformConnection(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	probe := &countingProbe{}
	uc.SetGlobalProbe(probe)
	uc.SetPlatformToggles(&fakeToggles{values: map[string]string{"ci_monitoring/grafana_internal_enabled": "false"}})
	rows, err := uc.ConnectionsHealth(context.Background(), model.ProviderGrafana)
	if err != nil {
		t.Fatalf("ConnectionsHealth: %v", err)
	}
	if probe.calls != 0 || len(rows) != 0 {
		t.Fatalf("probe calls = %d, rows = %+v", probe.calls, rows)
	}
}

func TestSaveConnectionEncryptsAndMasks(t *testing.T) {
	uc, repo := newUsecase(t, nil, nil)
	uc.SetCrypto(fakeCrypto{})
	view, err := uc.SaveConnection(context.Background(), model.ProviderGrafana, ciobsbiz.ConnectionInput{
		Provider: model.ProviderGrafana, Name: "external", BaseURL: "https://grafana.example.com/grafana/",
		AuthType: "bearer", Auth: &ciobsbiz.Credentials{Token: "tok-secret"},
	}, 0)
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	if view.Kind != model.ConnectionKindExternal || !view.TokenSet || view.PasswordSet {
		t.Fatalf("view = %+v", view)
	}
	if view.BaseURL != "https://grafana.example.com/grafana" {
		t.Fatalf("base = %q", view.BaseURL)
	}
	stored := repo.conns[view.ID]
	if strings.Contains(stored.AuthCipher, "tok-secret") || stored.AuthCipher == "" {
		t.Fatalf("cipher = %q", stored.AuthCipher)
	}
	rows, _ := uc.ListConnections(context.Background(), model.ProviderGrafana)
	if len(rows) != 2 || rows[1].Name != "external" {
		t.Fatalf("list = %+v", rows)
	}
}

func TestUpdateConnectionWithoutCredentialsKeepsStoredSecret(t *testing.T) {
	uc, repo := newUsecase(t, nil, nil)
	uc.SetCrypto(fakeCrypto{})
	created, err := uc.SaveConnection(context.Background(), model.ProviderGrafana, ciobsbiz.ConnectionInput{
		Provider: model.ProviderGrafana, Name: "external", BaseURL: "https://grafana.example.com/grafana",
		AuthType: "bearer", Auth: &ciobsbiz.Credentials{Token: "tok-secret"},
	}, 0)
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	cipher := repo.conns[created.ID].AuthCipher
	disabled := false
	updated, err := uc.SaveConnection(context.Background(), model.ProviderGrafana, ciobsbiz.ConnectionInput{
		Name: created.Name, BaseURL: created.BaseURL, AuthType: "bearer", Enabled: &disabled,
	}, created.ID)
	if err != nil {
		t.Fatalf("update without credentials: %v", err)
	}
	if updated.Enabled {
		t.Fatalf("updated = %+v", updated)
	}
	if repo.conns[created.ID].AuthCipher != cipher {
		t.Fatalf("credential was replaced")
	}
}

func TestGrafanaForCIExternalRoot(t *testing.T) {
	uc, _ := newUsecase(t, &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1"}}, nil)
	uc.SetCrypto(fakeCrypto{})
	conn, err := uc.SaveConnection(context.Background(), model.ProviderGrafana, ciobsbiz.ConnectionInput{
		Provider: model.ProviderGrafana, Name: "external", BaseURL: "https://grafana.example.com/grafana",
		AuthType: "bearer", Auth: &ciobsbiz.Credentials{Token: "tok"},
	}, 0)
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	if _, err := uc.SaveLink(context.Background(), model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		ConnectionID: conn.ID, DashboardUID: "dash",
		VarMapping: []ciobsbiz.VarMapping{{CIAttribute: "hostname", VarName: "device_id"}},
	}); err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	got, err := uc.GrafanaForCI(context.Background(), 7)
	if err != nil {
		t.Fatalf("GrafanaForCI: %v", err)
	}
	if got.Kind != model.ConnectionKindExternal || got.RootURL != "https://grafana.example.com/grafana" || got.Vars["device_id"] != "web-1" {
		t.Fatalf("got = %+v", got)
	}
}

func TestDeleteConnectionRefusesWhenReferenced(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	uc.SetCrypto(fakeCrypto{})
	conn, err := uc.SaveConnection(context.Background(), model.ProviderGrafana, ciobsbiz.ConnectionInput{
		Provider: model.ProviderGrafana, Name: "external", BaseURL: "https://grafana.example.com",
		AuthType: "bearer", Auth: &ciobsbiz.Credentials{Token: "tok"},
	}, 0)
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	if _, err := uc.SaveLink(context.Background(), model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		ConnectionID: conn.ID, DashboardUID: "dash",
	}); err != nil {
		t.Fatalf("SaveLink: %v", err)
	}
	if err := uc.DeleteConnection(context.Background(), conn.ID); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("delete err = %v", err)
	}
}

func TestSaveLinkRejectsWrongProviderConnection(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	uc.SetCrypto(fakeCrypto{})
	conn, err := uc.SaveConnection(context.Background(), model.ProviderGrafana, ciobsbiz.ConnectionInput{
		Provider: model.ProviderGrafana, Name: "external", BaseURL: "https://grafana.example.com",
		AuthType: "bearer", Auth: &ciobsbiz.Credentials{Token: "tok"},
	}, 0)
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	_, err = uc.SaveLink(context.Background(), model.ProviderPrometheus, 3, ciobsbiz.LinkInput{
		ConnectionID: conn.ID,
		LabelMapping: []ciobsbiz.LabelMapping{{CIAttribute: "hostname", PromLabel: "host"}},
	})
	if !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

type fakeDashboard struct {
	raw []byte
	err error
}

func (f fakeDashboard) FetchDashboardJSON(context.Context, string) ([]byte, error) {
	return f.raw, f.err
}

func intPtr(v int) *int    { return &v }
func boolPtr(v bool) *bool { return &v }

func TestConditionRoutingPriorityAndDefaultFallback(t *testing.T) {
	ci := &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1", "os": "linux"}}
	uc, _ := newUsecase(t, ci, nil)
	ctx := context.Background()
	mustCreate := func(in ciobsbiz.LinkInput) *ciobsbiz.LinkView {
		t.Helper()
		view, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, in)
		if err != nil {
			t.Fatalf("CreateLink: %v", err)
		}
		return view
	}
	mustCreate(ciobsbiz.LinkInput{
		DashboardUID: "windows", Priority: intPtr(10),
		Conditions: []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "windows"}},
	})
	mustCreate(ciobsbiz.LinkInput{
		DashboardUID: "linux", Priority: intPtr(20),
		Conditions: []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
	})
	mustCreate(ciobsbiz.LinkInput{DashboardUID: "default"})

	got, err := uc.GrafanaForCI(ctx, 7)
	if err != nil || !got.Configured || got.UID != "linux" {
		t.Fatalf("linux route = %+v, %v", got, err)
	}

	// A higher-priority linux rule wins over the lower-priority one.
	mustCreate(ciobsbiz.LinkInput{
		DashboardUID: "linux-preferred", Priority: intPtr(5),
		Conditions: []ciobsbiz.Condition{{Attribute: "os", Op: "regex", Value: "^lin"}},
	})
	got, err = uc.GrafanaForCI(ctx, 7)
	if err != nil || got.UID != "linux-preferred" {
		t.Fatalf("priority route = %+v, %v", got, err)
	}

	// Unknown attribute value falls through to the unconditional default.
	ci.Values["os"] = "solaris"
	got, err = uc.GrafanaForCI(ctx, 7)
	if err != nil || got.UID != "default" {
		t.Fatalf("default fallback = %+v, %v", got, err)
	}

	// Missing attribute fails every operator, including ne.
	delete(ci.Values, "os")
	only, _ := newUsecase(t, ci, nil)
	if _, err := only.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "not-windows",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "ne", Value: "windows"}},
	}); err != nil {
		t.Fatalf("CreateLink ne: %v", err)
	}
	got, err = only.GrafanaForCI(ctx, 7)
	if err != nil || got.Configured || got.Reason != "no_matching_link" {
		t.Fatalf("missing attribute ne = %+v, %v", got, err)
	}
}

func TestValidationRulesForLinks(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	ctx := context.Background()
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{DashboardUID: "d"}); err != nil {
		t.Fatalf("create default: %v", err)
	}
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{DashboardUID: "d2"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("second default err = %v", err)
	}
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "d3",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "regex", Value: "("}},
	}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("bad regex err = %v", err)
	}
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "d4",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
		VarMapping:   []ciobsbiz.VarMapping{{CIAttribute: "hostname", Value: "fixed", VarName: "host"}},
	}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("both attr and value err = %v", err)
	}
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "d5",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
		VarMapping:   []ciobsbiz.VarMapping{{Value: "  ", VarName: "theme"}},
	}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty fixed value err = %v", err)
	}

	// Legacy upsert updates the default and leaves conditional siblings alone.
	cond, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "linux",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
	})
	if err != nil {
		t.Fatalf("create conditional: %v", err)
	}
	legacy, err := uc.SaveLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "default-v2",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "ignored"}},
	})
	if err != nil {
		t.Fatalf("legacy SaveLink: %v", err)
	}
	if legacy.DashboardUID != "default-v2" || len(legacy.Conditions) != 0 {
		t.Fatalf("legacy view = %+v", legacy)
	}
	rows, err := uc.ListLinks(ctx, model.ProviderGrafana)
	if err != nil || len(rows) != 2 {
		t.Fatalf("links = %+v, %v", rows, err)
	}
	var sibling *ciobsbiz.LinkView
	for i := range rows {
		if rows[i].ID == cond.ID {
			sibling = &rows[i]
		}
	}
	if sibling == nil || len(sibling.Conditions) != 1 {
		t.Fatalf("conditional sibling changed: %+v", rows)
	}
}

func TestFixedVarMappingAndPresence(t *testing.T) {
	ci := &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1"}}
	uc, _ := newUsecase(t, ci, nil)
	ctx := context.Background()
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		VarMapping: []ciobsbiz.VarMapping{
			{CIAttribute: "hostname", VarName: "host"},
			{Value: "dark", VarName: "theme"},
		},
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := uc.GrafanaForCI(ctx, 7)
	if err != nil || !got.Configured {
		t.Fatalf("grafana = %+v, %v", got, err)
	}
	if got.Vars["host"] != "web-1" || got.Vars["theme"] != "dark" {
		t.Fatalf("vars = %+v", got.Vars)
	}
}

func TestPreviewConditionAndUpdateDelete(t *testing.T) {
	ci := &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1", "os": "linux"}}
	uc, _ := newUsecase(t, ci, nil)
	ctx := context.Background()
	mismatch, err := uc.PreviewLink(ctx, model.ProviderGrafana, 7, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "windows"}},
		VarMapping:   []ciobsbiz.VarMapping{{Value: "dark", VarName: "theme"}},
	})
	if err != nil || mismatch.ConditionMatched || mismatch.Reason != "condition_not_matched" || mismatch.Vars != nil {
		t.Fatalf("mismatch preview = %+v, %v", mismatch, err)
	}
	match, err := uc.PreviewLink(ctx, model.ProviderGrafana, 7, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
		VarMapping:   []ciobsbiz.VarMapping{{Value: "dark", VarName: "theme"}},
	})
	if err != nil || !match.ConditionMatched || match.Vars["theme"] != "dark" {
		t.Fatalf("match preview = %+v, %v", match, err)
	}

	created, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	updated, err := uc.UpdateLink(ctx, created.ID, ciobsbiz.LinkInput{
		Enabled: boolPtr(false), DashboardUID: "dash-2", Priority: intPtr(42),
		Conditions: []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
	})
	if err != nil || updated.ID != created.ID || updated.DashboardUID != "dash-2" || updated.Priority != 42 || updated.Enabled {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	if err := uc.DeleteLinkByID(ctx, created.ID); err != nil {
		t.Fatalf("DeleteLinkByID: %v", err)
	}
	if err := uc.DeleteLinkByID(ctx, created.ID); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("double delete err = %v", err)
	}

	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{DashboardUID: "default"}); err != nil {
		t.Fatalf("create default: %v", err)
	}
	if err := uc.DeleteLink(ctx, model.ProviderGrafana, 3); err != nil {
		t.Fatalf("legacy DeleteLink: %v", err)
	}
	if err := uc.DeleteLink(ctx, model.ProviderGrafana, 3); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("legacy delete missing err = %v", err)
	}
}

func TestDashboardVarsAndPromLabels(t *testing.T) {
	uc, _ := newUsecase(t, nil, fakeProm{labels: []string{"host", "__name__", "host", " "}})
	ctx := context.Background()
	uc.SetGlobalDashboardReader(fakeDashboard{raw: []byte(`{
		"dashboard": {"templating": {"list": [{"name": "host"}, {"name": "theme"}, {"name": "host"}, {"name": ""}]}}
	}`)})
	vars, err := uc.DashboardVars(ctx, 0, "dash")
	if err != nil || len(vars) != 2 || vars[0] != "host" || vars[1] != "theme" {
		t.Fatalf("DashboardVars = %v, %v", vars, err)
	}
	if _, err := uc.DashboardVars(ctx, 0, ""); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty uid err = %v", err)
	}
	labels, err := uc.PromLabels(ctx, 0)
	if err != nil || len(labels) != 2 || labels[0] != "__name__" || labels[1] != "host" {
		t.Fatalf("PromLabels = %v, %v", labels, err)
	}
}

func TestLegacyDefaultDeleteDoesNotRemoveConditional(t *testing.T) {
	uc, _ := newUsecase(t, nil, nil)
	ctx := context.Background()
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "linux",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := uc.DeleteLink(ctx, model.ProviderGrafana, 3); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("delete default with only conditional err = %v", err)
	}
	rows, err := uc.ListLinks(ctx, model.ProviderGrafana)
	if err != nil || len(rows) != 1 {
		t.Fatalf("conditional link was removed: %+v, %v", rows, err)
	}
}

func TestNativeURLParamsResolutionAndValidation(t *testing.T) {
	ci := &federationbiz.CMDBInstance{ID: 7, TypeID: 3, Values: map[string]any{"hostname": "web-1"}}
	uc, _ := newUsecase(t, ci, nil)
	ctx := context.Background()
	created, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		URLParams: []ciobsbiz.URLParam{
			{Name: "theme", Value: "dark"},
			{Name: "kiosk", CIAttribute: "hostname"},
		},
	})
	if err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	if len(created.URLParams) != 2 || created.URLParams[0].Name != "theme" || created.URLParams[0].Value != "dark" {
		t.Fatalf("view URLParams = %+v", created.URLParams)
	}
	got, err := uc.GrafanaForCI(ctx, 7)
	if err != nil || !got.Configured {
		t.Fatalf("GrafanaForCI = %+v, %v", got, err)
	}
	if got.Params["theme"] != "dark" || got.Params["kiosk"] != "web-1" {
		t.Fatalf("params = %+v", got.Params)
	}
	preview, err := uc.PreviewLink(ctx, model.ProviderGrafana, 7, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		URLParams:    []ciobsbiz.URLParam{{Name: "theme", Value: "light"}},
	})
	if err != nil || preview.Params["theme"] != "light" {
		t.Fatalf("preview params = %+v, %v", preview, err)
	}
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
		URLParams:    []ciobsbiz.URLParam{{Name: "", Value: "dark"}},
	}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty param name err = %v", err)
	}
	if _, err := uc.CreateLink(ctx, model.ProviderGrafana, 3, ciobsbiz.LinkInput{
		DashboardUID: "dash",
		Conditions:   []ciobsbiz.Condition{{Attribute: "os", Op: "eq", Value: "linux"}},
		URLParams:    []ciobsbiz.URLParam{{Name: "theme", CIAttribute: "hostname", Value: "dark"}},
	}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("both attr and value param err = %v", err)
	}
}
