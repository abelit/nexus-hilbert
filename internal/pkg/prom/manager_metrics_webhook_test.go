package prom

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func TestAlertmanagerWebhookMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	RegisterManagerMetrics(reg, nil)
	IncAlertmanagerWebhookRequest("accepted")
	IncAlertmanagerWebhookAuthFailure()
	AddAlertmanagerWebhookAlerts("created", 2)
	AddAlertmanagerWebhookAlerts("quarantined", 1)

	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	got := map[string]float64{}
	for _, f := range families {
		switch f.GetName() {
		case "nexus_hilbert_alertmanager_webhook_requests_total":
			for _, m := range f.GetMetric() {
				got["request:"+labels(m)] = m.GetCounter().GetValue()
			}
		case "nexus_hilbert_alertmanager_webhook_auth_failures_total":
			got["auth_failures"] = f.GetMetric()[0].GetCounter().GetValue()
		case "nexus_hilbert_alertmanager_webhook_alerts_total":
			for _, m := range f.GetMetric() {
				got["alert:"+labels(m)] = m.GetCounter().GetValue()
			}
		}
	}
	if got["request:outcome=accepted"] != 1 {
		t.Errorf("request accepted = %v, all=%v", got["request:outcome=accepted"], got)
	}
	if got["auth_failures"] != 1 {
		t.Errorf("auth failures = %v", got["auth_failures"])
	}
	if got["alert:outcome=created"] != 2 || got["alert:outcome=quarantined"] != 1 {
		t.Errorf("alert outcomes = %v", got)
	}
}

func labels(m *dto.Metric) string {
	out := ""
	for _, lp := range m.GetLabel() {
		if out != "" {
			out += ","
		}
		out += lp.GetName() + "=" + lp.GetValue()
	}
	return out
}
