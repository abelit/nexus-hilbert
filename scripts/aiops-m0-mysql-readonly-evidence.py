#!/usr/bin/env python3
"""Collect sanitized read-only MySQL evidence for M0/M1.5 gate preparation.

Authorization: user explicitly authorized read-only MySQL queries using the
local deploy/.env credentials on 2026-12-30. This script:
- uses only SELECT/SHOW queries (enforced by query whitelist and MySQL
  SET SESSION TRANSACTION READ ONLY);
- reads only aggregate counts, identifiers/config key names, and structural
  JSON summaries; never selects config_json, secrets, tokens, emails, names,
  phone numbers, alert summaries, message contents, or raw payloads;
- opens a short-lived kubectl port-forward to the cgzair-aiops MySQL service,
  closes it on exit, and never prints the password or DSN;
- never mutates any row/schema and never calls write HTTP/test-send paths.
"""
import argparse
import base64
import collections
import datetime
import json
import os
import re
import socket
import subprocess
import sys
import time

NAMESPACE = "cgzair-aiops"
SERVICE = "svc/nexus-hilbert-mysql"
CORE_TABLES = [
    "alert_rules", "notification_channels", "alert_incidents", "alert_events",
    "notification_deliveries", "alert_silences", "flows", "flow_runs",
    "flow_run_nodes", "investigation_reports", "chat_sessions", "chat_messages",
    "chat_tool_calls", "system_settings", "alert_form_bindings",
    "alert_form_binding_versions", "alert_form_binding_meta", "users", "orgs",
    "org_memberships", "alert_signal_heads", "alert_episodes",
    "alert_control_signals", "alert_processing_state", "alert_tasks",
]
COLUMN_TABLES = [
    "alert_rules", "notification_channels", "alert_incidents", "alert_events",
    "notification_deliveries", "alert_silences", "flows", "flow_runs",
    "investigation_reports", "chat_sessions", "system_settings",
    "alert_form_bindings", "alert_form_binding_versions", "users", "orgs",
    "org_memberships",
]
FORBIDDEN_SQL = re.compile(r"\b(INSERT|UPDATE|DELETE|DROP|ALTER|CREATE|TRUNCATE|GRANT|REVOKE|CALL|LOAD|HANDLER|LOCK|UNLOCK|RENAME|REPLACE\s+INTO|SET\s+GLOBAL|INTO\s+OUTFILE|INTO\s+DUMPFILE)\b", re.I)
ALLOWED_PREFIX = re.compile(r"^\s*(SELECT|SHOW)\b", re.I)


def now_utc():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def load_env_file(path):
    values = {}
    with open(path, encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, value = line.split("=", 1)
            key = key.strip()
            value = value.strip()
            if len(value) >= 2 and ((value[0] == value[-1] == '"') or (value[0] == value[-1] == "'")):
                value = value[1:-1]
            values[key] = value
    return values


def free_port():
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


class MySQLTunnel:
    def __init__(self):
        self.proc = None
        self.local_port = None

    def start(self):
        last_err = None
        for _ in range(5):
            self.local_port = free_port()
            self.proc = subprocess.Popen(
                ["kubectl", "-n", NAMESPACE, "port-forward", "--address", "127.0.0.1", SERVICE, f"{self.local_port}:3306"],
                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
            )
            deadline = time.time() + 10
            while time.time() < deadline:
                if self.proc.poll() is not None:
                    last_err = self.proc.stdout.read()[:200] if self.proc.stdout else "port-forward exited"
                    break
                try:
                    with socket.create_connection(("127.0.0.1", self.local_port), timeout=0.3):
                        return
                except OSError:
                    time.sleep(0.2)
            self.stop()
        raise RuntimeError(f"kubectl port-forward failed: {last_err}")

    def stop(self):
        if self.proc is not None:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=5)
            except Exception:
                self.proc.kill()
            self.proc = None


class MySQLReadOnly:
    def __init__(self, port, database, user, password):
        self.port = port
        self.database = database
        self.user = user
        self.password = password

    def query(self, sql):
        if not ALLOWED_PREFIX.match(sql) or FORBIDDEN_SQL.search(sql):
            raise ValueError(f"read-only query policy rejected SQL: {sql[:80]}")
        env = dict(os.environ)
        env["MYSQL_PWD"] = self.password
        proc = subprocess.run(
            [
                "mysql", "--protocol=TCP", "-h", "127.0.0.1", "-P", str(self.port),
                "-u", self.user, "-D", self.database, "--default-character-set=utf8mb4",
                "--batch", "--raw", "--skip-column-names",
                "--init-command=SET SESSION TRANSACTION READ ONLY",
                "-e", sql,
            ],
            env=env, capture_output=True, text=True, timeout=30,
        )
        if proc.returncode != 0:
            # Do not echo stderr blindly: it can contain DSN/user context.
            msg = proc.stderr.strip().splitlines()
            detail = msg[-1][:180] if msg else "mysql client failed"
            raise RuntimeError(f"query failed: {detail}")
        return [line.split("\t") for line in proc.stdout.splitlines() if line != ""]


def parse_null(val):
    return None if val == "NULL" else val


def parse_int(val):
    val = parse_null(val)
    return None if val is None else int(val)


def table_dict(rows, keys):
    out = {}
    for row in rows:
        row = list(row) + [""] * (len(keys) - len(row))
        out[row[0]] = {k: parse_null(v) for k, v in zip(keys[1:], row[1:])}
    return out


def sanitize_definition(raw_b64):
    try:
        raw = base64.b64decode(raw_b64).decode("utf-8")
        definition = json.loads(raw)
    except Exception:
        return {"parse_error": True}
    if not isinstance(definition, dict):
        return {"parse_error": True}
    fields = definition.get("fields") or []
    field_types = collections.Counter()
    referenced_labels = set()
    paths = []
    if isinstance(fields, list):
        for field in fields:
            if not isinstance(field, dict):
                continue
            field_types[str(field.get("type") or "")] += 1
            for key in ("path", "value_template"):
                value = field.get(key)
                if isinstance(value, str):
                    paths.append(value)
                elif isinstance(value, list):
                    paths.extend(x for x in value if isinstance(x, str))
        for field in fields:
            if isinstance(field, dict):
                for key in ("path", "template", "value_template"):
                    value = field.get(key)
                    if isinstance(value, str):
                        paths.append(value)
                    elif isinstance(value, list):
                        paths.extend(x for x in value if isinstance(x, str))
    match = definition.get("match") if isinstance(definition.get("match"), dict) else {}
    match_labels = match.get("labels") if isinstance(match.get("labels"), list) else []
    label_conditions = []
    for cond in match_labels:
        if isinstance(cond, dict):
            path = cond.get("path")
            op = cond.get("op")
            if isinstance(path, str):
                label_conditions.append({"path": path[:128], "op": str(op or "")[:32]})
    for text in paths + [str(c.get("path", "")) for c in match_labels if isinstance(c, dict)]:
        for token in re.findall(r"\b((?:cmdb|ci)_[a-z0-9_]+)\b", text):
            referenced_labels.add(token)
    events = definition.get("events") if isinstance(definition.get("events"), dict) else {}
    actions = {}
    for name in ("fired", "resolved"):
        spec = events.get(name) if isinstance(events.get(name), dict) else {}
        actions[name] = {"action": str(spec.get("action") or ""), "field_count": len(spec.get("fields") or [])}
    target = definition.get("target") if isinstance(definition.get("target"), dict) else {}
    display = definition.get("display") if isinstance(definition.get("display"), dict) else {}
    return {
        "target_app": str(target.get("app") or "")[:64],
        "match_receiver": str(match.get("receiver") or "")[:128],
        "match_label_conditions": label_conditions,
        "field_count": len(fields),
        "field_types": dict(sorted(field_types.items())),
        "event_actions": actions,
        "display_columns": len(display.get("columns") or []) if isinstance(display.get("columns"), list) else 0,
        "referenced_label_keys": sorted(referenced_labels),
        "cmdb_label_refs": sorted(x for x in referenced_labels if x.startswith("cmdb_")),
        "ci_label_refs": sorted(x for x in referenced_labels if x.startswith("ci_")),
        "uses_ci_labels": any(x.startswith("ci_") for x in referenced_labels),
        "uses_cmdb_labels": any(x.startswith("cmdb_") for x in referenced_labels),
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--env-file", default="deploy/.env")
    parser.add_argument("--out-dir", default="docs/superpowers/evidence/m1.5")
    args = parser.parse_args()
    env = load_env_file(args.env_file)
    user = env.get("MYSQL_USER", "")
    password = env.get("MYSQL_PASSWORD", "")
    database = env.get("MYSQL_DATABASE", "")
    if not user or not password or not database:
        print("missing MYSQL_USER/MYSQL_PASSWORD/MYSQL_DATABASE in deploy/.env", file=sys.stderr)
        return 2
    tunnel = MySQLTunnel()
    try:
        tunnel.start()
        db = MySQLReadOnly(tunnel.local_port, database, user, password)
        collected_at = now_utc()
        snapshot = {
            "schema": "aiops-m0-mysql-readonly-snapshot/v1",
            "data_classification": "live-readonly-sanitized-mysql",
            "collected_at_utc": collected_at,
            "method": "local deploy/.env read-only account through short-lived kubectl port-forward; SELECT/SHOW only; SET SESSION TRANSACTION READ ONLY; aggregate/structural output only; no config_json/secret/PII values",
            "database": database,
            "limitations": [
                "All identifiers are table/column/rule/binding metadata only; no emails, display names, phones, alert summaries, messages, or raw payloads were selected.",
                "notification_channels.config_json and alert_form_binding_versions.definition_json are never written to disk; only aggregate/structural summaries are retained.",
                "This snapshot does not replace named-owner signoff, Morse binding status, Mongo audit, or backup/restore drill evidence.",
            ],
        }
        version_row = db.query("SELECT VERSION(), @@version_comment, @@max_connections, @@max_user_connections, @@wait_timeout, @@innodb_buffer_pool_size, @@character_set_server, @@collation_server, @@time_zone, @@system_time_zone")[0]
        snapshot["server"] = {
            "version": version_row[0], "version_comment": version_row[1],
            "max_connections": parse_int(version_row[2]), "max_user_connections": parse_int(version_row[3]),
            "wait_timeout": parse_int(version_row[4]), "innodb_buffer_pool_size": parse_int(version_row[5]),
            "character_set_server": version_row[6], "collation_server": version_row[7],
            "time_zone": version_row[8], "system_time_zone": version_row[9],
            "sql_mode": db.query("SELECT @@sql_mode")[0][0],
            "database": db.query("SELECT DATABASE()")[0][0],
        }
        status_rows = db.query("SHOW GLOBAL STATUS WHERE Variable_name IN ('Uptime','Threads_connected','Threads_running','Max_used_connections','Questions','Com_select','Com_insert','Com_update','Com_delete')")
        snapshot["global_status"] = {k: parse_null(v) for k, v in status_rows}
        variable_rows = db.query("SHOW GLOBAL VARIABLES WHERE Variable_name IN ('max_connections','max_user_connections','wait_timeout','interactive_timeout','innodb_buffer_pool_size','character_set_server','collation_server','have_ssl','log_bin','binlog_format','binlog_expire_logs_seconds','expire_logs_days','sync_binlog','innodb_file_per_table','performance_schema','slow_query_log','long_query_time')")
        snapshot["global_variables"] = {k: parse_null(v) for k, v in variable_rows}
        table_rows = db.query("SELECT TABLE_NAME, TABLE_ROWS, DATA_LENGTH, INDEX_LENGTH, ENGINE FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE() ORDER BY TABLE_NAME")
        snapshot["tables"] = {
            r[0]: {"approx_rows": parse_int(r[1]), "data_length": parse_int(r[2]), "index_length": parse_int(r[3]), "engine": parse_null(r[4])}
            for r in table_rows
        }
        existing_tables = set(snapshot["tables"].keys())
        exact_counts = {}
        for table in CORE_TABLES:
            if table in existing_tables and re.fullmatch(r"[a-z0-9_]+", table):
                exact_counts[table] = parse_int(db.query(f"SELECT COUNT(*) FROM `{table}`")[0][0])
        snapshot["exact_table_counts"] = exact_counts
        column_rows = db.query("SELECT TABLE_NAME, COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME IN (" + ",".join("'" + t + "'" for t in COLUMN_TABLES) + ") ORDER BY TABLE_NAME, ORDINAL_POSITION")
        snapshot["schema_columns"] = {t: [] for t in COLUMN_TABLES}
        for t, c in column_rows:
            snapshot["schema_columns"].setdefault(t, []).append(c)
        tenant_cols = db.query("SELECT TABLE_NAME, COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND (LOWER(COLUMN_NAME) LIKE '%tenant%' OR LOWER(COLUMN_NAME) IN ('org_id')) ORDER BY TABLE_NAME, COLUMN_NAME")
        snapshot["tenant_or_org_columns"] = [{"table": r[0], "column": r[1]} for r in tenant_cols]

        # IAM/domain aggregate counts only.
        snapshot["iam"] = {
            "users_by_role_status_superuser": [
                {"role": r[0], "status": r[1], "is_superuser": r[2] == "1", "users": parse_int(r[3])}
                for r in db.query("SELECT role, status, is_superuser, COUNT(*) FROM users GROUP BY role, status, is_superuser ORDER BY role, status, is_superuser")
            ],
            "orgs_count": parse_int(db.query("SELECT COUNT(*) FROM orgs")[0][0]),
            "org_memberships_by_role": [
                {"role": r[0], "count": parse_int(r[1])}
                for r in db.query("SELECT role, COUNT(*) FROM org_memberships GROUP BY role ORDER BY role")
            ],
            "org_membership_distinct_users": parse_int(db.query("SELECT COUNT(DISTINCT user_id) FROM org_memberships")[0][0]),
            "integration_tokens_total": parse_int(db.query("SELECT COUNT(*) FROM iam_integration_tokens")[0][0]) if "iam_integration_tokens" in existing_tables else None,
            "integration_tokens_by_audience": [
                {
                    "audience": r[0],
                    "count": parse_int(r[1]),
                    "revoked": parse_int(r[2]),
                    "expired": parse_int(r[3]),
                    "last_used_present": parse_int(r[4]),
                    "tenant_id_present": parse_int(r[5]),
                }
                for r in db.query("SELECT COALESCE(NULLIF(audience,''),'<empty>'), COUNT(*), COALESCE(SUM(revoked_at IS NOT NULL),0), COALESCE(SUM(expires_at IS NOT NULL AND expires_at < UTC_TIMESTAMP()),0), COALESCE(SUM(last_used_at IS NOT NULL),0), COALESCE(SUM(tenant_id IS NOT NULL AND CAST(tenant_id AS CHAR) <> ''),0) FROM iam_integration_tokens GROUP BY audience ORDER BY audience")
            ] if "iam_integration_tokens" in existing_tables else [],
            "users_without_org_membership_total": parse_int(db.query("SELECT COUNT(*) FROM users u LEFT JOIN org_memberships m ON m.user_id=u.id WHERE m.id IS NULL")[0][0]),
        }
        # Alert rules (no deleted rows content; enabled keys only).
        snapshot["alert_rules"] = {
            "total": parse_int(db.query("SELECT COUNT(*) FROM alert_rules")[0][0]),
            "soft_deleted": parse_int(db.query("SELECT COUNT(*) FROM alert_rules WHERE deleted_at IS NOT NULL")[0][0]),
            "groups": [
                {"kind": r[0], "scope_type": r[1], "severity": r[2], "source_type": r[3], "enabled": r[4] == "1", "count": parse_int(r[5])}
                for r in db.query("SELECT kind, scope_type, severity, source_type, enabled, COUNT(*) FROM alert_rules WHERE deleted_at IS NULL GROUP BY kind, scope_type, severity, source_type, enabled ORDER BY kind, scope_type, severity, source_type, enabled")
            ],
            "enabled_rule_keys": [
                {"rule_key": r[0], "kind": r[1], "severity": r[2], "scope_type": r[3], "source_type": r[4]}
                for r in db.query("SELECT rule_key, kind, severity, scope_type, source_type FROM alert_rules WHERE deleted_at IS NULL AND enabled=1 ORDER BY rule_key")
            ],
        }
        snapshot["notification_channels"] = {
            "total": parse_int(db.query("SELECT COUNT(*) FROM notification_channels")[0][0]),
            "soft_deleted": parse_int(db.query("SELECT COUNT(*) FROM notification_channels WHERE deleted_at IS NOT NULL")[0][0]),
            "groups": [
                {"channel_type": r[0], "enabled": r[1] == "1", "match_severity_min": r[2], "match_scope_types": r[3], "count": parse_int(r[4])}
                for r in db.query("SELECT channel_type, enabled, match_severity_min, match_scope_types, COUNT(*) FROM notification_channels WHERE deleted_at IS NULL GROUP BY channel_type, enabled, match_severity_min, match_scope_types ORDER BY channel_type, enabled, match_severity_min, match_scope_types")
            ],
        }
        snapshot["alert_incidents"] = {
            "total": parse_int(db.query("SELECT COUNT(*) FROM alert_incidents")[0][0]),
            "soft_deleted": parse_int(db.query("SELECT COUNT(*) FROM alert_incidents WHERE deleted_at IS NOT NULL")[0][0]),
            "groups": [
                {"status": r[0], "severity": r[1], "source_type": r[2], "count": parse_int(r[3])}
                for r in db.query("SELECT status, severity, COALESCE(NULLIF(source_type,''),'<empty>') AS src, COUNT(*) FROM alert_incidents WHERE deleted_at IS NULL GROUP BY status, severity, src ORDER BY status, severity, src")
            ],
            "source_counts": {
                "null": parse_int(db.query("SELECT COALESCE(SUM(source_type IS NULL),0) FROM alert_incidents WHERE deleted_at IS NULL")[0][0]),
                "empty": parse_int(db.query("SELECT COALESCE(SUM(source_type=''),0) FROM alert_incidents WHERE deleted_at IS NULL")[0][0]),
                "builtin": parse_int(db.query("SELECT COALESCE(SUM(source_type='nexus_hilbert_builtin'),0) FROM alert_incidents WHERE deleted_at IS NULL")[0][0]),
                "prometheus_external": parse_int(db.query("SELECT COALESCE(SUM(source_type='prometheus_external'),0) FROM alert_incidents WHERE deleted_at IS NULL")[0][0]),
            },
            "time_bounds": dict(zip(["min_first_fired_at", "max_first_fired_at", "min_last_fired_at", "max_last_fired_at"], [parse_null(x) for x in db.query("SELECT MIN(first_fired_at), MAX(first_fired_at), MIN(last_fired_at), MAX(last_fired_at) FROM alert_incidents WHERE deleted_at IS NULL")[0]])),
            "fired_last_24h": parse_int(db.query("SELECT COALESCE(SUM(first_fired_at >= UTC_TIMESTAMP() - INTERVAL 1 DAY),0) FROM alert_incidents WHERE deleted_at IS NULL")[0][0]),
            "fired_last_7d": parse_int(db.query("SELECT COALESCE(SUM(first_fired_at >= UTC_TIMESTAMP() - INTERVAL 7 DAY),0) FROM alert_incidents WHERE deleted_at IS NULL")[0][0]),
            "lifecycle": {
                "resolved_with_resolved_at": parse_int(db.query("SELECT COALESCE(SUM(status='resolved' AND resolved_at IS NOT NULL),0) FROM alert_incidents WHERE deleted_at IS NULL")[0][0]),
                "acknowledged_with_ack_at": parse_int(db.query("SELECT COALESCE(SUM(acknowledged_at IS NOT NULL),0) FROM alert_incidents WHERE deleted_at IS NULL")[0][0]),
                "resolved_duration_seconds": {
                    "count": parse_int(db.query("SELECT COUNT(*) FROM alert_incidents WHERE deleted_at IS NULL AND resolved_at IS NOT NULL AND first_fired_at IS NOT NULL")[0][0]),
                    "min": parse_int(db.query("SELECT COALESCE(MIN(TIMESTAMPDIFF(SECOND, first_fired_at, resolved_at)),0) FROM alert_incidents WHERE deleted_at IS NULL AND resolved_at IS NOT NULL AND first_fired_at IS NOT NULL")[0][0]),
                    "avg": float(db.query("SELECT COALESCE(AVG(TIMESTAMPDIFF(SECOND, first_fired_at, resolved_at)),0) FROM alert_incidents WHERE deleted_at IS NULL AND resolved_at IS NOT NULL AND first_fired_at IS NOT NULL")[0][0]),
                    "max": parse_int(db.query("SELECT COALESCE(MAX(TIMESTAMPDIFF(SECOND, first_fired_at, resolved_at)),0) FROM alert_incidents WHERE deleted_at IS NULL AND resolved_at IS NOT NULL AND first_fired_at IS NOT NULL")[0][0]),
                },
            },
        }
        snapshot["alert_events"] = {
            "total": parse_int(db.query("SELECT COUNT(*) FROM alert_events")[0][0]),
            "groups": [
                {"event_type": r[0], "severity": r[1], "count": parse_int(r[2])}
                for r in db.query("SELECT event_type, severity, COUNT(*) FROM alert_events GROUP BY event_type, severity ORDER BY event_type, severity")
            ],
            "by_actor_type": [
                {"actor_type": r[0], "count": parse_int(r[1])}
                for r in db.query("SELECT COALESCE(NULLIF(actor_type,''),'<empty>'), COUNT(*) FROM alert_events GROUP BY actor_type ORDER BY actor_type LIMIT 20")
            ],
        }
        snapshot["notification_deliveries"] = {
            "total": parse_int(db.query("SELECT COUNT(*) FROM notification_deliveries")[0][0]),
            "by_status": [
                {"status": r[0], "count": parse_int(r[1]), "sum_attempts": parse_int(r[2]), "min_created_at": parse_null(r[3]), "max_created_at": parse_null(r[4])}
                for r in db.query("SELECT status, COUNT(*), COALESCE(SUM(attempt_count),0), MIN(created_at), MAX(created_at) FROM notification_deliveries WHERE deleted_at IS NULL GROUP BY status ORDER BY status")
            ],
            "by_channel_type_status": [
                {"channel_type": r[0], "status": r[1], "count": parse_int(r[2])}
                for r in db.query("SELECT COALESCE(c.channel_type,'<missing>') AS t, d.status, COUNT(*) FROM notification_deliveries d LEFT JOIN notification_channels c ON c.id=d.channel_id WHERE d.deleted_at IS NULL GROUP BY t, d.status ORDER BY t, d.status")
            ],
        }
        snapshot["alert_silences"] = {
            "total": parse_int(db.query("SELECT COUNT(*) FROM alert_silences")[0][0]),
            "by_status": [{"status": r[0], "count": parse_int(r[1])} for r in db.query("SELECT status, COUNT(*) FROM alert_silences WHERE deleted_at IS NULL GROUP BY status ORDER BY status")],
        }
        snapshot["flows"] = {
            "definitions_total": parse_int(db.query("SELECT COUNT(*) FROM flows")[0][0]) if "flows" in existing_tables else None,
            "definitions_by_enabled": [{"enabled": r[0] == "1", "count": parse_int(r[1])} for r in db.query("SELECT enabled, COUNT(*) FROM flows WHERE deleted_at IS NULL GROUP BY enabled ORDER BY enabled")] if "flows" in existing_tables else [],
            "runs_by_status_trigger": [{"status": r[0], "trigger_type": r[1], "count": parse_int(r[2]), "min_created_at": parse_null(r[3]), "max_created_at": parse_null(r[4])} for r in db.query("SELECT status, trigger_type, COUNT(*), MIN(created_at), MAX(created_at) FROM flow_runs GROUP BY status, trigger_type ORDER BY status, trigger_type")] if "flow_runs" in existing_tables else [],
            "run_nodes_by_status": [{"status": r[0], "count": parse_int(r[1])} for r in db.query("SELECT status, COUNT(*) FROM flow_run_nodes GROUP BY status ORDER BY status")] if "flow_run_nodes" in existing_tables else [],
        }
        snapshot["investigations"] = {
            "reports_total": parse_int(db.query("SELECT COUNT(*) FROM investigation_reports")[0][0]),
            "by_status": [{"status": r[0], "count": parse_int(r[1]), "sum_tool_calls": parse_int(r[2]), "max_tool_calls": parse_int(r[3])} for r in db.query("SELECT status, COUNT(*), COALESCE(SUM(tool_call_count),0), COALESCE(MAX(tool_call_count),0) FROM investigation_reports WHERE deleted_at IS NULL GROUP BY status ORDER BY status")],
            "ready_duration": [{"count": parse_int(r[0]), "avg_seconds": float(r[1]) if parse_null(r[1]) is not None else None, "max_seconds": parse_int(r[2])} for r in db.query("SELECT COUNT(*), COALESCE(AVG(TIMESTAMPDIFF(SECOND, created_at, ready_at)),0), COALESCE(MAX(TIMESTAMPDIFF(SECOND, created_at, ready_at)),0) FROM investigation_reports WHERE deleted_at IS NULL AND status='ready' AND ready_at IS NOT NULL")],
            "chat_sessions_by_kind": [{"kind": r[0], "initiator": r[1], "count": parse_int(r[2])} for r in db.query("SELECT kind, initiator, COUNT(*) FROM chat_sessions GROUP BY kind, initiator ORDER BY kind, initiator")],
        }
        if "audit_logs" in existing_tables:
            snapshot["audit_logs"] = {
                "total": parse_int(db.query("SELECT COUNT(*) FROM audit_logs")[0][0]),
                "time_bounds": dict(zip(["min_occurred_at", "max_occurred_at"], [parse_null(x) for x in db.query("SELECT MIN(occurred_at), MAX(occurred_at) FROM audit_logs")[0]])),
                "top_action_resource_status": [
                    {"action": r[0], "resource_type": r[1], "status": r[2], "count": parse_int(r[3])}
                    for r in db.query("SELECT COALESCE(NULLIF(action,''),'<empty>'), COALESCE(NULLIF(resource_type,''),'<empty>'), COALESCE(NULLIF(status,''),'<empty>'), COUNT(*) FROM audit_logs GROUP BY action, resource_type, status ORDER BY COUNT(*) DESC LIMIT 50")
                ],
                "top_error_codes": [
                    {"error_code": r[0], "count": parse_int(r[1])}
                    for r in db.query("SELECT COALESCE(NULLIF(error_code,''),'<empty>'), COUNT(*) FROM audit_logs WHERE COALESCE(error_code,'') <> '' GROUP BY error_code ORDER BY COUNT(*) DESC LIMIT 20")
                ],
            }
        else:
            snapshot["audit_logs"] = {"total": None}
        snapshot["system_settings"] = [
            {"category": r[0], "key": r[1], "sensitive": r[2] == "1"}
            for r in db.query("SELECT category, `key`, `sensitive` FROM system_settings ORDER BY category, `key`")
        ]
        binding_rows = db.query("SELECT `key`, enabled, priority, active_version, updated_at FROM alert_form_bindings ORDER BY id")
        snapshot["alert_bindings"] = {
            "bindings": [
                {"key": r[0], "enabled": r[1] == "1", "priority": parse_int(r[2]), "active_version": parse_int(r[3]), "updated_at": parse_null(r[4])}
                for r in binding_rows
            ],
            "meta": [{"revision": parse_int(r[0]), "initialized": r[1] == "1", "updated_at": parse_null(r[2])} for r in db.query("SELECT revision, initialized, updated_at FROM alert_form_binding_meta ORDER BY id LIMIT 1")],
            "active_definitions": [],
        }
        active_rows = db.query("SELECT b.`key`, b.active_version, REPLACE(TO_BASE64(v.definition_json), CHAR(10), '') FROM alert_form_bindings b JOIN alert_form_binding_versions v ON v.binding_key=b.`key` AND v.version=b.active_version WHERE b.active_version > 0 ORDER BY b.`key`")
        for key, ver, b64 in active_rows:
            summary = sanitize_definition(b64)
            summary["binding_key"] = key
            summary["version"] = parse_int(ver)
            snapshot["alert_bindings"]["active_definitions"].append(summary)
        snapshot["alert_bindings"]["unpublished_count"] = sum(1 for b in snapshot["alert_bindings"]["bindings"] if b["active_version"] == 0)
        os.makedirs(args.out_dir, exist_ok=True)
        out_path = os.path.join(args.out_dir, "g-mysql-readonly-snapshot.json")
        with open(out_path, "w", encoding="utf-8") as fh:
            json.dump(snapshot, fh, ensure_ascii=False, indent=2)
            fh.write("\n")
        print(json.dumps({
            "path": out_path,
            "collected_at_utc": collected_at,
            "server": snapshot["server"],
            "tables_count": len(snapshot["tables"]),
            "exact_counts_present": {k: v for k, v in snapshot["exact_table_counts"].items() if k in ("alert_rules", "notification_channels", "alert_incidents", "alert_events", "notification_deliveries", "alert_silences", "flows", "flow_runs", "investigation_reports", "alert_form_bindings")},
            "iam": snapshot["iam"],
            "binding_summary": snapshot["alert_bindings"],
        }, ensure_ascii=False, indent=2))
    finally:
        tunnel.stop()


if __name__ == "__main__":
    sys.exit(main())
