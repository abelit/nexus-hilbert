#!/usr/bin/env python3
"""Unit tests for read-only M0 evidence helper scripts (no cluster access)."""
import importlib.util
import json
import pathlib
import sys
import types
import unittest


def load_script(name):
    path = pathlib.Path(__file__).parent / name
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class BaselineToolTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.baseline = load_script("aiops-m0-g04-baseline-sample.py")
        cls.status = load_script("aiops-m0-morse-bindings-status-readonly.py")
        if "pymongo" not in sys.modules:
            fake_pymongo = types.ModuleType("pymongo")
            fake_pymongo.MongoClient = object
            sys.modules["pymongo"] = fake_pymongo
        cls.mongo = load_script("aiops-m0-mongo-readonly-audit.py")
        cls.am = load_script("aiops-m0-alertmanager-readonly-snapshot.py")
        cls.manager = load_script("aiops-m0-manager-metrics-readonly.py")

    def test_aggregate_morse_logs_keeps_zero_keys_and_never_returns_lines(self):
        lines = [
            "INFO binding sync failed to save LKG: timeout after 10s",
            "INFO 保存告警到 alert_instances 完成，共 3 条",
            "INFO 流程实例处理完成，firing 投递数: 2，resolved 更新数量: 1",
            "ERROR 创建宜搭流程实例失败: boom",
            "INFO 告警 a1 的宜搭投递已存在，跳过建单",
            'INFO: 10.0.0.1:1234 - "POST /api/v1/webhook/dingtalk/blackhole HTTP/1.1" 200 OK',
            'INFO: 10.0.0.1:1234 - "POST /api/v1/webhook/dingtalk/yida/instances/default HTTP/1.1" 201 Created',
        ]
        result = self.baseline.aggregate_morse_logs(lines)
        self.assertEqual(result["total_log_lines"], 7)
        self.assertEqual(result["counts"]["binding_sync_save_lkg_failed"], 1)
        self.assertEqual(result["counts"]["binding_sync_save_lkg_failed_timeout"], 1)
        self.assertEqual(result["counts"]["yida_create_failed"], 1)
        self.assertEqual(result["counts"]["binding_sync_fetch_failed"], 0)
        self.assertEqual(result["delivery_summary"]["db_save_ok_batches"], 1)
        self.assertEqual(result["delivery_summary"]["db_save_ok_alerts_sum"], 3)
        self.assertEqual(result["delivery_summary"]["yida_process_ok_batches"], 1)
        self.assertEqual(result["delivery_summary"]["yida_firing_delivered_sum"], 2)
        self.assertEqual(result["delivery_summary"]["yida_resolved_updated_sum"], 1)
        self.assertEqual(result["delivery_summary"]["yida_existing_fired_skipped"], 1)
        self.assertEqual(result["http_post_routes"]["blackhole"], 1)
        self.assertEqual(result["http_post_routes"]["yida_instances"], 1)
        self.assertEqual(result["http_post_routes"]["webhook_other"], 0)
        self.assertEqual(result["http_status_classes"]["2xx"], 2)
        self.assertFalse(result["raw_logs_stored"])
        self.assertNotIn("text", result)

    def test_evaluate_window_does_not_close_gate_before_24h(self):
        result = self.baseline.evaluate_window(
            baseline_start_utc="2026-12-30T02:47:07Z",
            sample_time_utc="2026-12-30T03:05:00Z",
            min_hours=24,
            max_hours=72,
            post_baseline_failed_samples=0,
        )
        self.assertFalse(result["min_window_hours_met"])
        self.assertEqual(result["gate_status"], "collecting")
        self.assertFalse(result["gate_closed"])

    def test_evaluate_window_marks_window_met_but_pending_signoff(self):
        result = self.baseline.evaluate_window(
            baseline_start_utc="2026-12-30T02:47:07Z",
            sample_time_utc="2026-12-31T04:00:00Z",
            min_hours=24,
            max_hours=72,
            post_baseline_failed_samples=0,
        )
        self.assertTrue(result["min_window_hours_met"])
        self.assertTrue(result["within_target_window"])
        self.assertEqual(result["gate_status"], "window_met_pending_signoff")
        self.assertFalse(result["gate_closed"])

    def test_evaluate_window_does_not_claim_failure_free_when_scan_missing(self):
        result = self.baseline.evaluate_window(
            baseline_start_utc="2026-12-30T02:47:07Z",
            sample_time_utc="2026-12-30T03:05:00Z",
            min_hours=24,
            max_hours=72,
            post_baseline_failed_samples=None,
        )
        self.assertFalse(result["failure_scan_available"])
        self.assertIsNone(result["post_baseline_failure_free_from_prom_scan"])

    def test_sanitize_status_response_projects_only_safe_fields(self):
        body = {
            "status": "success",
            "code": 200,
            "message": "操作成功",
            "data": {
                "source": "synced",
                "revision": 11,
                "initialized": True,
                "fetched_at": "2026-12-30T02:50:00+00:00",
                "bindings": [
                    {"key": "default", "enabled": True, "version": 6, "priority": 0, "fields": [{"secret": "x"}], "name": "sensitive"}
                ],
                "secret_extra": "must-not-leak",
            },
        }
        result = self.status.sanitize_status_response(
            body, 200, "2026-12-30T03:00:00Z", "env:MORSE_READ_KEY"
        )
        self.assertTrue(result["ok"])
        self.assertEqual(result["data"]["source"], "synced")
        self.assertEqual(result["data"]["bindings"][0], {"key": "default", "enabled": True, "version": 6, "priority": 0})
        text = repr(result)
        self.assertNotIn("must-not-leak", text)
        self.assertNotIn("sensitive", text)
        self.assertNotIn("secret_extra", text)

    def test_mongo_summarize_doc_omits_sensitive_values(self):
        doc = {
            "alert_id": "id-secret",
            "fingerprint": "fp-secret",
            "status": "firing",
            "sources": ["yidaflow"],
            "alertname": "DemoAlert",
            "group_key": "gk-secret",
            "alertmanager": {"receiver": "nexus-morse_send_to_yidaflow", "status": "firing", "version": "4"},
            "alert": {
                "labels": {"severity": "critical", "level": "1", "environment": "prod", "alertname": "DemoAlert", "owner": "secret@example.com"},
                "status": "firing",
                "startsAt": "2026-12-30T00:00:00Z",
                "fingerprint": "fp-secret",
            },
            "events": [{"type": "fired", "source": "alertmanager", "at": "2026-12-30T00:00:00Z", "push_id": "push-secret", "group_key": "gk-secret", "note": "note-secret"}],
            "notifications": [{"channel": "yida_flow", "event_type": "fired", "status": "success", "target": "https://secret", "external_id": "ext-secret", "error_message": "err-secret", "request_snapshot": {"email": "secret@example.com"}}],
            "delivery_claims": {"yida_flow": {"fired": "secret"}},
            "notify_data": {"yida_flow": {"fields": "secret"}},
            "notify_summary": {"channels": ["yida_flow"], "last_status": "success", "success_count": 1, "failed_count": 0},
            "incidents": [],
        }
        result = self.mongo.summarize_alert_doc(doc)
        text = json.dumps(result, ensure_ascii=False)
        for sentinel in ("secret@example.com", "https://secret", "push-secret", "gk-secret", "note-secret", "ext-secret", "err-secret", "id-secret", "fp-secret"):
            self.assertNotIn(sentinel, text)
        self.assertTrue(result["alert_id_sha256"])
        self.assertEqual(result["notify_data_top_keys"], ["yida_flow"])
        self.assertEqual(result["delivery_claims_top_keys"], ["yida_flow"])
        self.assertEqual(result["notifications"][0]["target_present"], True)
        self.assertEqual(result["notifications"][0]["external_id_present"], True)

    def test_alertmanager_sanitize_drops_sensitive_labels_annotations_urls(self):
        alerts = [{
            "fingerprint": "secret-fp",
            "labels": {"alertname": "DemoAlert", "severity": "critical", "ci_data_owner_phone": "13800000000"},
            "annotations": {"summary": "secret-summary", "description": "secret-description"},
            "generatorURL": "https://secret.example/graph",
            "status": {"state": "active", "silencedBy": [], "inhibitedBy": ["id1"], "mutedBy": []},
            "receivers": [{"name": "nxmorse_send_to_yidaflow"}],
            "startsAt": "2026-12-30T00:00:00Z",
            "endsAt": "2026-12-30T01:00:00Z",
            "updatedAt": "2026-12-30T00:00:00Z",
        }]
        result = self.am.sanitize_alerts(alerts)
        text = json.dumps(result, ensure_ascii=False)
        for sentinel in ("13800000000", "secret-summary", "secret-description", "secret.example", "secret-fp"):
            self.assertNotIn(sentinel, text)
        self.assertEqual(result["items"][0]["labels_allowlist"]["alertname"], "DemoAlert")
        self.assertEqual(result["items"][0]["inhibited_by_id_count"], 1)
        self.assertTrue(result["items"][0]["has_generator_url"])
        groups = self.am.sanitize_groups([{"receiver": {"name": "nxmorse_send_to_blackhole"}, "labels": {"alertname": "DemoAlert"}, "routeLabels": {}}])
        self.assertFalse(groups["items"][0]["route_labels_present"])

    def test_manager_metrics_only_outputs_allowlisted_sums(self):
        lines = [
            'nexus_hilbert_http_requests_total{method="GET",route="/api/v1/alerts/incidents",status="4xx"} 2',
            'nexus_hilbert_http_requests_total{method="GET",route="/api/v1/alerts/incidents",status="2xx",user_id="secret@example.com"} 3',
            'not_a_metric{route="/secret"} 1',
        ]
        result = self.manager.aggregate_http_requests(lines)
        text = json.dumps(result, ensure_ascii=False)
        self.assertNotIn("secret@example.com", text)
        self.assertNotIn("/secret", text)
        self.assertEqual(result["by_status_class"], {"2xx": 3.0, "4xx": 2.0})

    def test_compare_bindings_reports_mismatches(self):
        status = {
            "ok": True,
            "data": {
                "source": "lkg",
                "revision": 11,
                "initialized": True,
                "fetched_at": "2026-12-22T02:47:53+00:00",
                "bindings": [{"key": "default", "enabled": True, "version": 6, "priority": 0}],
            },
        }
        hilbert = {
            "alert_bindings": {
                "bindings": [{"key": "default", "enabled": True, "active_version": 6, "priority": 0}],
                "meta": [{"revision": 11, "initialized": True}],
            }
        }
        mongo = {
            "binding_cache": {
                "revision": 11,
                "initialized": True,
                "fetched_at": "2026-12-22T02:47:53.055000Z",
                "bindings": [{"key": "default", "enabled": True, "version": 6, "priority": 0}],
            }
        }
        parity = self.status.compare_bindings(status, hilbert, mongo)
        self.assertTrue(parity["metadata_parity_ok"])
        self.assertTrue(parity["fetched_at_matches_mongo_lkg"])
        self.assertFalse(parity["source_synced"])
        self.assertEqual(parity["mismatches"], [])
        self.assertTrue(any("source" in note for note in parity["notes"]))

        status["data"]["source"] = "synced"
        status["data"]["revision"] = 12
        parity2 = self.status.compare_bindings(status, hilbert, mongo)
        self.assertFalse(parity2["metadata_parity_ok"])
        self.assertTrue(parity2["source_synced"])
        self.assertTrue(parity2["fetched_at_matches_mongo_lkg"])
        self.assertTrue(any("revision" in item for item in parity2["mismatches"]))


if __name__ == "__main__":
    unittest.main()
