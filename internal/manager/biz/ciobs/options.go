package ciobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/ciobs"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	pkggrafana "github.com/abelit/nexus-hilbert/internal/pkg/grafana"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

// DashboardVars returns the template variable names defined on a Grafana
// dashboard so the settings editor can offer them as mapping targets.
func (u *Usecase) DashboardVars(ctx context.Context, connectionID uint64, uid string) ([]string, error) {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return nil, fmt.Errorf("%w: dashboard uid is required", errs.ErrInvalid)
	}
	var raw []byte
	var err error
	if connectionID == 0 {
		internalOn, ierr := u.internalEnabled(ctx, model.ProviderGrafana)
		if ierr != nil {
			return nil, ierr
		}
		if !internalOn {
			return nil, fmt.Errorf("%w: the platform grafana connection is disabled", errs.ErrConflict)
		}
		if u.globalDash == nil {
			return nil, fmt.Errorf("%w: grafana is not configured", errs.ErrConflict)
		}
		raw, err = u.globalDash.FetchDashboardJSON(ctx, uid)
	} else {
		conn, cerr := u.resolveConnection(ctx, model.ProviderGrafana, connectionID)
		if cerr != nil {
			return nil, cerr
		}
		creds, oerr := u.open(conn.AuthCipher, conn.ID)
		if oerr != nil {
			return nil, oerr
		}
		hc := insecureHTTPClient(conn.TLSInsecure)
		var client *pkggrafana.Client
		if conn.AuthType == "basic" {
			client = pkggrafana.NewWithBasicAuth(conn.BaseURL, creds.Username, creds.Password, hc)
		} else {
			client = pkggrafana.New(conn.BaseURL, creds.Token, hc)
		}
		raw, err = client.FetchDashboard(ctx, uid)
	}
	if err != nil {
		if errors.Is(err, pkggrafana.ErrDashboardNotFound) {
			return nil, fmt.Errorf("%w: dashboard %s", errs.ErrNotFound, uid)
		}
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	return parseDashboardVarNames(raw)
}

func parseDashboardVarNames(raw []byte) ([]string, error) {
	var env struct {
		Dashboard struct {
			Templating struct {
				List []struct {
					Name string `json:"name"`
				} `json:"list"`
			} `json:"templating"`
		} `json:"dashboard"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("%w: decode grafana dashboard: %v", ErrUpstream, err)
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(env.Dashboard.Templating.List))
	for _, item := range env.Dashboard.Templating.List {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// PromLabels returns the label names known to Prometheus for the chosen
// connection so the settings editor can offer them as mapping targets.
func (u *Usecase) PromLabels(ctx context.Context, connectionID uint64) ([]string, error) {
	var labels []string
	var err error
	if connectionID == 0 {
		internalOn, ierr := u.internalEnabled(ctx, model.ProviderPrometheus)
		if ierr != nil {
			return nil, ierr
		}
		if !internalOn {
			return nil, fmt.Errorf("%w: the platform prometheus connection is disabled", errs.ErrConflict)
		}
		if u.prom == nil {
			return nil, fmt.Errorf("%w: prometheus is not configured", errs.ErrConflict)
		}
		labels, err = u.prom.Labels(ctx)
	} else {
		conn, cerr := u.resolveConnection(ctx, model.ProviderPrometheus, connectionID)
		if cerr != nil {
			return nil, cerr
		}
		creds, oerr := u.open(conn.AuthCipher, conn.ID)
		if oerr != nil {
			return nil, oerr
		}
		hc, herr := promHTTPClient(creds, conn.TLSInsecure)
		if herr != nil {
			return nil, herr
		}
		labels, err = promquery.NewWithHTTPClient(conn.BaseURL, hc, u.log).Labels(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(labels))
	for _, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
	}
	sort.Strings(out)
	return out, nil
}
