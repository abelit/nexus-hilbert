#!/usr/bin/env python3
"""Collect sanitized read-only Alertmanager groups/alerts/silences evidence.

Uses only kubectl get --raw service proxy against the Alertmanager service.
Never reads Secret/config credentials, never modifies routes/alerts/silences,
and never stores raw alert labels, annotations, generator URLs, matcher values,
silence comments/authors, or arbitrary Alertmanager config values.
"""
import argparse
import collections
import datetime
import hashlib
import json
import os
import pathlib
import re
import subprocess
import sys

NAMESPACE = "cgzair-aiops"
AM_SERVICE = "kps-kube-prometheus-stack-alertmanager:9093"
DEFAULT_OUT = "docs/superpowers/evidence/m1.5/g-19-alertmanager-groups-status.json"
SAFE_NAME_RE = re.compile(r"^[A-Za-z0-9_.:-]{1,64}$")
SAFE_SHORT_RE = re.compile(r"^[A-Za-z0-9_.:/-]{1,120}$")
ROUTE_LABEL_KEYS = (
    "alertname", "severity", "level", "ci_mon_alert_enabled", "ci_mon_enabled",
    "environment", "prometheus", "source", "cluster", "cluster_uid", "cluster_id",
)


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def safe_name(value):
    if isinstance(value, str) and SAFE_NAME_RE.fullmatch(value):
        return value
    if value is None:
        return None
    return "<other>"


def safe_short(value):
    if isinstance(value, str) and SAFE_SHORT_RE.fullmatch(value):
        return value
    if value is None:
        return None
    return "<other>"


def sha256_text(value):
    if not isinstance(value, str) or not value:
        return None
    return hashlib.sha256(value.encode("utf-8")).hexdigest()


def safe_labels(labels, allow):
    if not isinstance(labels, dict):
        return {}
    out = {}
    for key in allow:
        if key in labels:
            val = labels.get(key)
            out[key] = safe_short(val) if isinstance(val, str) else None
    return out


def safe_receiver_name(receiver):
    if isinstance(receiver, dict):
        return safe_name(receiver.get("name"))
    return safe_name(receiver)


def group_identity(receiver, group_labels):
    payload = json.dumps({"receiver": receiver, "labels": group_labels}, ensure_ascii=False, sort_keys=True)
    return hashlib.sha256(payload.encode("utf-8")).hexdigest()


def ids_len(value):
    return len(value) if isinstance(value, list) else 0


def sanitize_groups(groups):
    rows = []
    receiver_counts = collections.Counter()
    for idx, group in enumerate(groups or []):
        if not isinstance(group, dict):
            continue
        receiver_name = safe_receiver_name(group.get("receiver"))
        if receiver_name:
            receiver_counts[receiver_name] += 1
        labels_raw = group.get("labels") if isinstance(group.get("labels"), dict) else {}
        labels_safe = safe_labels(labels_raw, ROUTE_LABEL_KEYS)
        route_raw = group.get("routeLabels") if isinstance(group.get("routeLabels"), dict) else {}
        route_safe = safe_labels(route_raw, ROUTE_LABEL_KEYS)
        alerts = group.get("alerts") if isinstance(group.get("alerts"), list) else []
        states = collections.Counter()
        silenced = inhibited = muted = silenced_ids = inhibited_ids = muted_ids = 0
        alertnames = collections.Counter()
        for alert in alerts:
            if not isinstance(alert, dict):
                continue
            status = alert.get("status") if isinstance(alert.get("status"), dict) else {}
            state = safe_name(status.get("state")) or "unknown"
            states[state] += 1
            sb = ids_len(status.get("silencedBy"))
            ib = ids_len(status.get("inhibitedBy"))
            mb = ids_len(status.get("mutedBy"))
            silenced += 1 if sb else 0
            inhibited += 1 if ib else 0
            muted += 1 if mb else 0
            silenced_ids += sb
            inhibited_ids += ib
            muted_ids += mb
            labels = alert.get("labels") if isinstance(alert.get("labels"), dict) else {}
            name = safe_short(labels.get("alertname"))
            if name:
                alertnames[name] += 1
        rows.append({
            "group_index": idx + 1,
            "group_id_sha256": group_identity(receiver_name, labels_safe),
            "receiver": receiver_name,
            "group_labels_allowlist": labels_safe,
            "non_allowlisted_group_label_key_count": max(0, len(labels_raw) - len(labels_safe)),
            "route_labels_present": bool(route_raw),
            "route_labels_allowlist": route_safe,
            "route_label_key_count": len(route_raw),
            "alert_count": len(alerts),
            "alerts_by_state": dict(sorted(states.items())),
            "silenced_alert_count": silenced,
            "inhibited_alert_count": inhibited,
            "muted_alert_count": muted,
            "silenced_by_id_count": silenced_ids,
            "inhibited_by_id_count": inhibited_ids,
            "muted_by_id_count": muted_ids,
            "alertnames": dict(sorted(alertnames.items())),
        })
    sizes = [row["alert_count"] for row in rows]
    hist = collections.Counter(str(size) for size in sizes)
    return {
        "total": len(rows),
        "max_group_size": max(sizes) if sizes else 0,
        "size_histogram": dict(sorted(hist.items(), key=lambda item: int(item[0]))),
        "groups_by_receiver": dict(sorted(receiver_counts.items())),
        "items": rows,
    }


def sanitize_alerts(alerts):
    rows = []
    states = collections.Counter()
    severities = collections.Counter()
    alertnames = collections.Counter()
    receiver_names = collections.Counter()
    for idx, alert in enumerate(alerts or []):
        if not isinstance(alert, dict):
            continue
        status = alert.get("status") if isinstance(alert.get("status"), dict) else {}
        state = safe_name(status.get("state")) or "unknown"
        states[state] += 1
        labels_raw = alert.get("labels") if isinstance(alert.get("labels"), dict) else {}
        labels_safe = safe_labels(labels_raw, ROUTE_LABEL_KEYS)
        sev = labels_safe.get("severity")
        severities[sev if sev else "<missing>"] += 1
        name = safe_short(labels_raw.get("alertname"))
        if name:
            alertnames[name] += 1
        receivers = []
        raw_receivers = alert.get("receivers") if isinstance(alert.get("receivers"), list) else []
        for receiver in raw_receivers:
            rn = safe_receiver_name(receiver)
            if rn:
                receivers.append(rn)
                receiver_names[rn] += 1
        annotations = alert.get("annotations") if isinstance(alert.get("annotations"), dict) else {}
        rows.append({
            "alert_ref_sha256": sha256_text(alert.get("fingerprint")),
            "labels_allowlist": labels_safe,
            "non_allowlisted_label_key_count": max(0, len(labels_raw) - len(labels_safe)),
            "status_state": state,
            "silenced_by_id_count": ids_len(status.get("silencedBy")),
            "inhibited_by_id_count": ids_len(status.get("inhibitedBy")),
            "muted_by_id_count": ids_len(status.get("mutedBy")),
            "receivers": sorted(set(receivers)),
            "starts_at": alert.get("startsAt"),
            "ends_at": alert.get("endsAt"),
            "updated_at": alert.get("updatedAt"),
            "has_generator_url": bool(alert.get("generatorURL")),
            "annotations_key_count": len(annotations),
        })
    return {
        "total": len(rows),
        "by_state": dict(sorted(states.items())),
        "by_severity": dict(sorted(severities.items())),
        "receivers_counts": dict(sorted(receiver_names.items())),
        "distinct_alertnames": len(alertnames),
        "top_alertnames": alertnames.most_common(15),
        "route_label_allowlist": list(ROUTE_LABEL_KEYS),
        "items": rows,
    }


def sanitize_silences(silences):
    rows = []
    states = collections.Counter()
    for idx, silence in enumerate(silences or []):
        if not isinstance(silence, dict):
            continue
        status = silence.get("status") if isinstance(silence.get("status"), dict) else {}
        state = safe_name(status.get("state")) or "unknown"
        states[state] += 1
        matchers = silence.get("matchers") if isinstance(silence.get("matchers"), list) else []
        matcher_names = collections.Counter()
        for matcher in matchers:
            if isinstance(matcher, dict):
                matcher_names[safe_name(matcher.get("name")) or "<other>"] += 1
        rows.append({
            "silence_index": idx + 1,
            "id_sha256": sha256_text(silence.get("id")),
            "state": state,
            "starts_at": silence.get("startsAt"),
            "ends_at": silence.get("endsAt"),
            "updated_at": silence.get("updatedAt"),
            "matcher_count": len(matchers),
            "matcher_name_counts": dict(sorted(matcher_names.items())),
            "matcher_regex_count": sum(1 for m in matchers if isinstance(m, dict) and m.get("isRegex") is True),
            "matcher_equal_count": sum(1 for m in matchers if isinstance(m, dict) and m.get("isEqual") is True),
            "has_created_by": bool(silence.get("createdBy")),
            "has_comment": bool(silence.get("comment")),
        })
    return {
        "total": len(rows),
        "by_state": dict(sorted(states.items())),
        "items": rows,
    }


def get_proxy_json(path, timeout=25):
    raw_path = f"/api/v1/namespaces/{NAMESPACE}/services/{AM_SERVICE}/proxy{path}"
    proc = subprocess.run(["kubectl", "get", "--raw", raw_path], capture_output=True, text=True, timeout=timeout)
    if proc.returncode != 0:
        return None, (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl raw get failed")[:180]
    try:
        return json.loads(proc.stdout), None
    except json.JSONDecodeError as exc:
        return None, str(exc)[:150]


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", default=DEFAULT_OUT)
    args = parser.parse_args()
    out_path = pathlib.Path(args.out)
    groups_raw, err_groups = get_proxy_json("/api/v2/alerts/groups")
    alerts_raw, err_alerts = get_proxy_json("/api/v2/alerts")
    silences_raw, err_silences = get_proxy_json("/api/v2/silences")
    result = {
        "ok": not any([err_groups, err_alerts, err_silences]),
        "schema": "aiops-m0-alertmanager-readonly-snapshot/v1",
        "data_classification": "live-readonly-sanitized-alertmanager",
        "collected_at_utc": utc_now(),
        "method": "read-only kubectl get --raw Alertmanager API proxy; in-memory allowlist projection only; no raw labels/annotations/generator URLs/matcher values/silence comments/authors or config values stored",
        "limitations": [
            "Alertmanager API does not expose resolved alerts or real groupKey; group_id_sha256 is a synthetic hash of allowlisted group labels + receiver, not the Alertmanager groupKey.",
            "Alertmanager API routeLabels are observed as returned; empty routeLabels is recorded as such and does not prove internal routing state.",
            "Active alert labels are projected to an allowlist; non-allowlisted key values are omitted and only a count is recorded.",
        ],
    }
    if err_groups:
        result["groups"] = {"error": err_groups}
    else:
        result["groups"] = sanitize_groups(groups_raw)
    if err_alerts:
        result["alerts"] = {"error": err_alerts}
    else:
        result["alerts"] = sanitize_alerts(alerts_raw)
    if err_silences:
        result["silences"] = {"error": err_silences}
    else:
        result["silences"] = sanitize_silences(silences_raw)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({
        "ok": result["ok"],
        "out": str(out_path),
        "groups": result.get("groups", {}).get("total") if isinstance(result.get("groups"), dict) else None,
        "alerts": result.get("alerts", {}).get("total") if isinstance(result.get("alerts"), dict) else None,
        "silences": result.get("silences", {}).get("total") if isinstance(result.get("silences"), dict) else None,
    }, ensure_ascii=False, indent=2))
    return 0 if result["ok"] else 1


if __name__ == "__main__":
    sys.exit(main())
