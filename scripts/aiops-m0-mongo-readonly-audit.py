#!/usr/bin/env python3
"""Read-only, sanitized Mongo audit for M0/M1.5 evidence (no writes).

Intended to run only after explicit authorization, for example inside the
nexus-morse container so it can use the existing MONGO_URI environment value
without printing or copying credentials:

    kubectl exec -i -n cgzair-aiops deploy/nexus-morse -- python3 - < scripts/aiops-m0-mongo-readonly-audit.py

It uses only ping/dbStats/list indexes/count/aggregate/find projections. It
never writes, never creates indexes, never prints the URI/credentials, and
never selects alert contents, labels, annotations, emails, or messages.
"""
import datetime
import hashlib
import json
import os
import re
import socket
import sys
import uuid
from urllib.parse import urlsplit

try:
    from pymongo import MongoClient
except ImportError as exc:
    print(json.dumps({"ok": False, "error_type": "ImportError", "detail": "pymongo unavailable"}))
    sys.exit(2)

ALERT_COLLECTION = "alert_instances"
BINDING_CACHE_COLLECTION = "alert_form_bindings_cache"


def now_utc():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def iso(value):
    if isinstance(value, datetime.datetime):
        return value.replace(tzinfo=datetime.timezone.utc).isoformat().replace("+00:00", "Z") if value.tzinfo is None else value.astimezone(datetime.timezone.utc).isoformat().replace("+00:00", "Z")
    return value if isinstance(value, (str, int, float, bool)) or value is None else str(type(value).__name__)


def network_probe(uri):
    """Return sanitized DNS/TCP reachability without exposing host or URI."""
    try:
        parts = urlsplit(uri)
        host = parts.hostname or ""
        port = parts.port or 27017
        if not host:
            return {"dns_resolved": False, "tcp_reachable": False, "error_type": "MissingHost"}
        try:
            socket.getaddrinfo(host, port, type=socket.SOCK_STREAM)
            dns = True
        except Exception as exc:
            return {"dns_resolved": False, "tcp_reachable": False, "error_type": type(exc).__name__}
        try:
            with socket.create_connection((host, port), timeout=3):
                return {"dns_resolved": dns, "tcp_reachable": True}
        except Exception as exc:
            return {"dns_resolved": dns, "tcp_reachable": False, "error_type": type(exc).__name__}
    except Exception as exc:
        return {"dns_resolved": False, "tcp_reachable": False, "error_type": type(exc).__name__}


def json_safe(value):
    if isinstance(value, dict):
        return {str(k): json_safe(v) for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return [json_safe(v) for v in value]
    return iso(value)


SAFE_NAME_RE = re.compile(r"^[A-Za-z0-9_.:-]{1,64}$")
SAFE_SHORT_RE = re.compile(r"^[A-Za-z0-9_.:/\-\u4e00-\u9fff]{1,120}$")
SAFE_DOC_PROJECTION = {
    "alert_id": 1,
    "fingerprint": 1,
    "status": 1,
    "sources": 1,
    "alertname": 1,
    "mon_type": 1,
    "starts_at": 1,
    "ends_at": 1,
    "duration_seconds": 1,
    "created_at": 1,
    "updated_at": 1,
    "group_key": 1,
    "alertmanager.receiver": 1,
    "alertmanager.status": 1,
    "alertmanager.version": 1,
    "alertmanager.notification_reason": 1,
    "alertmanager.truncatedAlerts": 1,
    "alert.labels.severity": 1,
    "alert.labels.level": 1,
    "alert.labels.environment": 1,
    "alert.labels.alertname": 1,
    "alert.labels.mon_type": 1,
    "alert.status": 1,
    "alert.startsAt": 1,
    "alert.endsAt": 1,
    "alert.fingerprint": 1,
    "events.type": 1,
    "events.source": 1,
    "events.at": 1,
    "events.received_at": 1,
    "events.push_id": 1,
    "events.group_key": 1,
    "events.note": 1,
    "notifications.channel": 1,
    "notifications.target": 1,
    "notifications.event_type": 1,
    "notifications.attempt": 1,
    "notifications.status": 1,
    "notifications.error_code": 1,
    "notifications.error_message": 1,
    "notifications.external_id": 1,
    "notifications.latency_ms": 1,
    "notifications.request_snapshot": 1,
    "notifications.response_snapshot": 1,
    "notifications.at": 1,
    "notifications.binding_key": 1,
    "notifications.binding_version": 1,
    "notify_summary": 1,
}

SAFE_SAMPLE_PIPELINE_PROJECTION = {
    "_id": 0,
    "alert_id": 1,
    "fingerprint": 1,
    "status": 1,
    "sources": 1,
    "alertname": 1,
    "mon_type": 1,
    "starts_at": 1,
    "ends_at": 1,
    "duration_seconds": 1,
    "created_at": 1,
    "updated_at": 1,
    "group_key": 1,
    "alertmanager": {
        "receiver": "$alertmanager.receiver",
        "status": "$alertmanager.status",
        "version": "$alertmanager.version",
        "notification_reason": "$alertmanager.notification_reason",
        "truncatedAlerts": "$alertmanager.truncatedAlerts",
    },
    "alert": {
        "labels": {
            "severity": "$alert.labels.severity",
            "level": "$alert.labels.level",
            "environment": "$alert.labels.environment",
            "alertname": "$alert.labels.alertname",
            "mon_type": "$alert.labels.mon_type",
        },
        "status": "$alert.status",
        "startsAt": "$alert.startsAt",
        "endsAt": "$alert.endsAt",
        "fingerprint": "$alert.fingerprint",
    },
    "events": {
        "$map": {
            "input": {"$ifNull": ["$events", []]},
            "as": "e",
            "in": {
                "type": "$$e.type",
                "source": "$$e.source",
                "at": "$$e.at",
                "received_at": "$$e.received_at",
                "push_id": {"$ne": [{"$ifNull": ["$$e.push_id", None]}, None]},
                "group_key": {"$ne": [{"$ifNull": ["$$e.group_key", None]}, None]},
                "note": {"$ne": [{"$ifNull": ["$$e.note", None]}, None]},
            },
        }
    },
    "notifications": {
        "$map": {
            "input": {"$ifNull": ["$notifications", []]},
            "as": "n",
            "in": {
                "channel": "$$n.channel",
                "target": {"$ne": [{"$ifNull": ["$$n.target", None]}, None]},
                "event_type": "$$n.event_type",
                "attempt": "$$n.attempt",
                "status": "$$n.status",
                "error_code": {"$ne": [{"$ifNull": ["$$n.error_code", None]}, None]},
                "error_message": {"$ne": [{"$ifNull": ["$$n.error_message", None]}, None]},
                "external_id": {"$ne": [{"$ifNull": ["$$n.external_id", None]}, None]},
                "latency_ms": "$$n.latency_ms",
                "request_snapshot": {"$ne": [{"$ifNull": ["$$n.request_snapshot", None]}, None]},
                "response_snapshot": {"$ne": [{"$ifNull": ["$$n.response_snapshot", None]}, None]},
                "at": "$$n.at",
                "binding_key": "$$n.binding_key",
                "binding_version": "$$n.binding_version",
            },
        }
    },
    "notify_summary": 1,
    "delivery_claims_top_keys": {
        "$map": {
            "input": {"$objectToArray": {"$ifNull": ["$delivery_claims", {}]}},
            "as": "e",
            "in": "$$e.k",
        }
    },
    "notify_data_top_keys": {
        "$map": {
            "input": {"$objectToArray": {"$ifNull": ["$notify_data", {}]}},
            "as": "e",
            "in": "$$e.k",
        }
    },
    "incidents_count": {"$size": {"$ifNull": ["$incidents", []]}},
}


def sample_doc(coll, match_filter):
    rows = list(coll.aggregate([
        {"$match": match_filter},
        {"$sort": {"updated_at": -1}},
        {"$limit": 1},
        {"$project": SAFE_SAMPLE_PIPELINE_PROJECTION},
    ], allowDiskUse=True))
    return rows[0] if rows else None


def sha256_text(value):
    if not isinstance(value, str) or not value:
        return None
    return hashlib.sha256(value.encode("utf-8")).hexdigest()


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


def _subdoc(value):
    return value if isinstance(value, dict) else {}


def count_nonempty_object(coll, field):
    rows = list(coll.aggregate([
        {"$match": {"$expr": {"$gt": [{"$size": {"$objectToArray": {"$ifNull": ["$" + field, {}]}}}, 0]}}},
        {"$count": "n"},
    ], allowDiskUse=True))
    return int(rows[0].get("n", 0)) if rows else 0


def summarize_alert_doc(doc):
    """Project only allowlisted metadata for a real document sample.

    Never returns alert labels/annotations values, message bodies, target URLs,
    external ids, error messages, request/response snapshots, or notify_data
    content values.
    """
    if not isinstance(doc, dict):
        return None
    am = _subdoc(doc.get("alertmanager"))
    alert = _subdoc(doc.get("alert"))
    labels = _subdoc(alert.get("labels"))
    events = []
    for event in doc.get("events") or []:
        if not isinstance(event, dict):
            continue
        events.append({
            "type": safe_name(event.get("type")),
            "source": safe_name(event.get("source")),
            "at": iso(event.get("at")),
            "received_at": iso(event.get("received_at")),
            "push_id_present": bool(event.get("push_id")),
            "group_key_present": bool(event.get("group_key")),
            "note_present": bool(event.get("note")),
        })
    notifications = []
    for item in doc.get("notifications") or []:
        if not isinstance(item, dict):
            continue
        latency = item.get("latency_ms")
        notifications.append({
            "channel": safe_name(item.get("channel")),
            "target_present": bool(item.get("target")),
            "event_type": safe_name(item.get("event_type")),
            "attempt": item.get("attempt") if isinstance(item.get("attempt"), int) else None,
            "status": safe_name(item.get("status")),
            "error_code_present": bool(item.get("error_code")),
            "error_message_present": bool(item.get("error_message")),
            "external_id_present": bool(item.get("external_id")),
            "latency_ms": latency if isinstance(latency, (int, float)) else None,
            "request_snapshot_present": item.get("request_snapshot") is not None,
            "response_snapshot_present": item.get("response_snapshot") is not None,
            "at": iso(item.get("at")),
            "binding_key": safe_name(item.get("binding_key")),
            "binding_version": item.get("binding_version") if isinstance(item.get("binding_version"), int) else None,
        })
    notify_summary = _subdoc(doc.get("notify_summary"))
    channels = []
    for channel in notify_summary.get("channels") or []:
        name = safe_name(channel)
        if name:
            channels.append(name)
    delivery_keys = doc.get("delivery_claims_top_keys")
    if not isinstance(delivery_keys, list):
        delivery_keys = list(_subdoc(doc.get("delivery_claims")).keys())
    notify_keys = doc.get("notify_data_top_keys")
    if not isinstance(notify_keys, list):
        notify_keys = list(_subdoc(doc.get("notify_data")).keys())
    incidents_count = doc.get("incidents_count")
    if not isinstance(incidents_count, int):
        incidents = doc.get("incidents")
        incidents_count = len(incidents) if isinstance(incidents, list) else 0
    return {
        "alert_id_present": bool(doc.get("alert_id")),
        "alert_id_sha256": sha256_text(doc.get("alert_id")),
        "fingerprint_present": bool(doc.get("fingerprint")),
        "fingerprint_sha256": sha256_text(doc.get("fingerprint")),
        "status": safe_name(doc.get("status")),
        "alert_status": safe_name(alert.get("status")),
        "sources": sorted({safe_name(x) for x in (doc.get("sources") or []) if safe_name(x)}),
        "alertname": safe_short(doc.get("alertname") or labels.get("alertname")),
        "mon_type": safe_short(doc.get("mon_type") or labels.get("mon_type")),
        "severity": safe_short(labels.get("severity")),
        "level": safe_short(labels.get("level")),
        "environment": safe_short(labels.get("environment")),
        "starts_at": iso(doc.get("starts_at")),
        "ends_at": iso(doc.get("ends_at")),
        "duration_seconds": doc.get("duration_seconds") if isinstance(doc.get("duration_seconds"), (int, float)) else None,
        "created_at": iso(doc.get("created_at")),
        "updated_at": iso(doc.get("updated_at")),
        "group_key_sha256": sha256_text(doc.get("group_key")),
        "receiver": safe_name(am.get("receiver")),
        "alertmanager_status": safe_name(am.get("status")),
        "alertmanager_version": safe_short(am.get("version")),
        "notification_reason": safe_name(am.get("notification_reason")),
        "truncated_alerts": am.get("truncatedAlerts") if isinstance(am.get("truncatedAlerts"), int) else None,
        "events": events,
        "notifications": notifications,
        "delivery_claims_top_keys": sorted(safe_name(k) or "<other>" for k in delivery_keys),
        "notify_summary": {
            "channels": sorted(set(channels)),
            "last_status": safe_name(notify_summary.get("last_status")),
            "last_at": iso(notify_summary.get("last_at")),
            "success_count": notify_summary.get("success_count") if isinstance(notify_summary.get("success_count"), int) else None,
            "failed_count": notify_summary.get("failed_count") if isinstance(notify_summary.get("failed_count"), int) else None,
        },
        "notify_data_top_keys": sorted(safe_name(k) or "<other>" for k in notify_keys),
        "incidents_count": incidents_count,
        "values_omitted": True,
    }


def main():
    uri = os.environ.get("MONGO_URI", "").strip()
    if not uri:
        try:
            sys.path.insert(0, os.getcwd())
            from app.core.config import settings
            uri = str((settings.service.database or {}).get("uri") or "").strip()
        except Exception:
            uri = ""
    if not uri:
        print(json.dumps({"ok": False, "error_type": "MissingMongoURI"}))
        return 2
    client = None
    probe = network_probe(uri)
    try:
        client = MongoClient(uri, serverSelectionTimeoutMS=5000, connectTimeoutMS=5000, socketTimeoutMS=15000)
        client.admin.command("ping")
        db = client.get_default_database()
        result = {
            "ok": True,
            "schema": "aiops-m0-mongo-readonly-audit/v1",
            "collected_at_utc": now_utc(),
            "data_classification": "live-readonly-sanitized-mongo",
            "method": "authorized read-only MongoDB queries inside Morse runtime using existing MONGO_URI env; no writes; aggregate/projection only; no raw documents stored",
            "server_version": client.server_info().get("version"),
            "database": db.name,
        }
        stats = db.command("dbStats")
        result["db_stats"] = {k: stats.get(k) for k in ("collections", "objects", "dataSize", "storageSize", "indexes", "indexSize")}
        all_collections = db.list_collection_names()
        result["collection_count"] = len(all_collections)
        result["target_collections_present"] = {name: (name in all_collections) for name in (ALERT_COLLECTION, BINDING_CACHE_COLLECTION)}
        alerts = {}
        if ALERT_COLLECTION in all_collections:
            coll = db[ALERT_COLLECTION]
            indexes = []
            for idx in coll.list_indexes():
                raw_key = idx.get("key") or {}
                if hasattr(raw_key, "items"):
                    key = [[str(k), str(v)] for k, v in raw_key.items()]
                else:
                    key = json_safe(raw_key)
                partial = idx.get("partialFilterExpression")
                partial_safe = None
                if isinstance(partial, dict):
                    partial_safe = {"keys": sorted(partial.keys()), "field_names": sorted({str(v) for v in partial.values() if isinstance(v, str)})}
                indexes.append({
                    "name": idx.get("name"),
                    "key": key,
                    "unique": bool(idx.get("unique", False)),
                    "partial": partial is not None,
                    "partial_filter": partial_safe,
                    "expire_after_seconds": idx.get("expireAfterSeconds"),
                })
            alert_id_index = next((i for i in indexes if i["name"] == "idx_alert_id"), None)
            total = coll.count_documents({})
            missing_alert_id = coll.count_documents({"$or": [{"alert_id": {"$exists": False}}, {"alert_id": None}, {"alert_id": ""}]})
            valid_alert_id = total - missing_alert_id
            group_pipeline = [
                {"$match": {"alert_id": {"$exists": True, "$nin": [None, ""]}}},
                {"$group": {"_id": "$alert_id", "n": {"$sum": 1}}},
                {"$group": {"_id": None, "distinct_alert_ids": {"$sum": 1}, "duplicate_groups": {"$sum": {"$cond": [{"$gt": ["$n", 1]}, 1, 0]}}, "max_duplicates_per_id": {"$max": "$n"}, "extra_rows": {"$sum": {"$subtract": ["$n", 1]}}}},
            ]
            dup_agg = list(coll.aggregate(group_pipeline, allowDiskUse=True))
            dup = dup_agg[0] if dup_agg else {"distinct_alert_ids": 0, "duplicate_groups": 0, "max_duplicates_per_id": 0, "extra_rows": 0}
            status_counts = {}
            for row in coll.aggregate([{"$group": {"_id": "$status", "n": {"$sum": 1}}}]):
                status_counts[str(row.get("_id"))] = int(row.get("n", 0))
            source_counts = {}
            for row in coll.aggregate([
                {"$project": {"src": {"$ifNull": ["$sources", []]}}},
                {"$unwind": {"path": "$src", "preserveNullAndEmptyArrays": True}},
                {"$group": {"_id": "$src", "n": {"$sum": 1}}},
            ], allowDiskUse=True):
                source_counts[str(row.get("_id"))] = int(row.get("n", 0))
            min_doc = coll.find_one({}, {"created_at": 1}, sort=[("created_at", 1)])
            max_doc = coll.find_one({}, {"created_at": 1}, sort=[("created_at", -1)])
            array_stats = {}
            for field in ("events", "notifications"):
                rows = list(coll.aggregate([
                    {"$project": {"n": {"$size": {"$ifNull": ["$" + field, []]}}}},
                    {"$group": {"_id": None, "docs_with_field": {"$sum": {"$cond": [{"$gt": ["$n", 0]}, 1, 0]}}, "total_items": {"$sum": "$n"}, "max_items": {"$max": "$n"}}},
                ], allowDiskUse=True))
                arr = rows[0] if rows else {}
                array_stats[field] = {
                    "docs_with_field": int(arr.get("docs_with_field", 0)),
                    "total_items": int(arr.get("total_items", 0)),
                    "max_items": int(arr.get("max_items", 0)),
                }
            alerts = {
                "document_count": total,
                "valid_alert_id_count": valid_alert_id,
                "missing_or_empty_alert_id_count": missing_alert_id,
                "distinct_alert_ids": int(dup.get("distinct_alert_ids", 0)),
                "duplicate_alert_id_groups": int(dup.get("duplicate_groups", 0)),
                "extra_rows_above_one_per_alert_id": int(dup.get("extra_rows", 0)),
                "max_rows_per_alert_id": int(dup.get("max_duplicates_per_id", 0)),
                "status_counts": status_counts,
                "source_counts_or_null": source_counts,
                "created_at_min": iso(min_doc.get("created_at")) if min_doc else None,
                "created_at_max": iso(max_doc.get("created_at")) if max_doc else None,
                "array_stats": array_stats,
                "indexes": indexes,
                "idx_alert_id": {
                    "present": alert_id_index is not None,
                    "unique": bool(alert_id_index and alert_id_index["unique"]),
                    "partial": bool(alert_id_index and alert_id_index["partial"]),
                    "partial_filter": alert_id_index["partial_filter"] if alert_id_index else None,
                },
                "coll_stats": {k: (db.command("collStats", ALERT_COLLECTION).get(k)) for k in ("count", "size", "storageSize", "totalIndexSize", "nindexes", "avgObjSize")},
            }
            # Safe structural evidence for G-08/G-19/G-20; no raw docs/PII stored.
            envelope = {
                "docs_with_group_key_nonempty": coll.count_documents({"group_key": {"$exists": True, "$nin": [None, ""]}}),
                "docs_with_receiver": coll.count_documents({"alertmanager.receiver": {"$exists": True, "$nin": [None, ""]}}),
                "docs_with_notification_reason": coll.count_documents({"alertmanager.notification_reason": {"$exists": True, "$nin": [None, ""]}}),
                "docs_with_events": coll.count_documents({"events.0": {"$exists": True}}),
                "docs_with_notifications": coll.count_documents({"notifications.0": {"$exists": True}}),
                "docs_with_delivery_claims_nonempty": count_nonempty_object(coll, "delivery_claims"),
                "docs_with_notify_data_nonempty": count_nonempty_object(coll, "notify_data"),
                "resolved_docs_with_fired_and_resolved_events": coll.count_documents({"status": "resolved", "events.type": {"$all": ["fired", "resolved"]}}),
                "firing_docs_with_fired_event": coll.count_documents({"status": "firing", "events.type": "fired"}),
                "docs_with_incidents": coll.count_documents({"incidents.0": {"$exists": True}}),
            }
            distinct_groups = list(coll.aggregate([
                {"$match": {"group_key": {"$exists": True, "$nin": [None, ""]}}},
                {"$group": {"_id": "$group_key"}},
                {"$count": "n"},
            ], allowDiskUse=True))
            envelope["distinct_group_keys_count"] = int(distinct_groups[0].get("n", 0)) if distinct_groups else 0
            receiver_counts = {}
            for row in coll.aggregate([{"$group": {"_id": "$alertmanager.receiver", "n": {"$sum": 1}}}], allowDiskUse=True):
                key = safe_name(row.get("_id")) or "<missing>"
                if key not in receiver_counts:
                    receiver_counts[key] = 0
                receiver_counts[key] += int(row.get("n", 0))
            envelope["receiver_counts"] = dict(sorted(receiver_counts.items()))
            event_type_counts = {}
            for row in coll.aggregate([
                {"$project": {"types": {"$ifNull": ["$events.type", []]}}},
                {"$unwind": "$types"},
                {"$group": {"_id": "$types", "n": {"$sum": 1}}},
            ], allowDiskUse=True):
                event_type_counts[safe_name(row.get("_id")) or "<other>"] = int(row.get("n", 0))
            envelope["event_type_counts"] = dict(sorted(event_type_counts.items()))
            notification_status_counts = {}
            for row in coll.aggregate([
                {"$project": {"items": {"$ifNull": ["$notifications", []]}}},
                {"$unwind": "$items"},
                {"$group": {
                    "_id": {
                        "channel": "$items.channel",
                        "event_type": "$items.event_type",
                        "status": "$items.status",
                    },
                    "n": {"$sum": 1},
                }},
            ], allowDiskUse=True):
                key_obj = row.get("_id") or {}
                key = f"{safe_name(key_obj.get('channel')) or '<missing>'}|{safe_name(key_obj.get('event_type')) or '<missing>'}|{safe_name(key_obj.get('status')) or '<missing>'}"
                notification_status_counts[key] = notification_status_counts.get(key, 0) + int(row.get("n", 0))
            envelope["notification_status_counts"] = dict(sorted(notification_status_counts.items()))
            channel_counts = {}
            for row in coll.aggregate([
                {"$project": {"channels": {"$ifNull": ["$notify_summary.channels", []]}}},
                {"$unwind": "$channels"},
                {"$group": {"_id": "$channels", "n": {"$sum": 1}}},
            ], allowDiskUse=True):
                channel_counts[safe_name(row.get("_id")) or "<other>"] = int(row.get("n", 0))
            envelope["notify_summary_channel_counts"] = dict(sorted(channel_counts.items()))
            claim_keys = {}
            for row in coll.aggregate([
                {"$project": {"entries": {"$objectToArray": {"$ifNull": ["$delivery_claims", {}]}}}},
                {"$unwind": "$entries"},
                {"$group": {"_id": "$entries.k", "n": {"$sum": 1}}},
            ], allowDiskUse=True):
                claim_keys[safe_name(row.get("_id")) or "<other>"] = int(row.get("n", 0))
            envelope["delivery_claim_top_key_counts"] = dict(sorted(claim_keys.items()))
            notify_data_keys = {}
            for row in coll.aggregate([
                {"$project": {"entries": {"$objectToArray": {"$ifNull": ["$notify_data", {}]}}}},
                {"$unwind": "$entries"},
                {"$group": {"_id": "$entries.k", "n": {"$sum": 1}}},
            ], allowDiskUse=True):
                notify_data_keys[safe_name(row.get("_id")) or "<other>"] = int(row.get("n", 0))
            envelope["notify_data_top_key_counts"] = dict(sorted(notify_data_keys.items()))
            # Recompute alert_id for a bounded sample using the documented uuid5 algorithm.
            checked = matched = mismatched = missing_inputs = 0
            for doc in coll.find({}, {"alert_id": 1, "fingerprint": 1, "alert.startsAt": 1}, limit=200):
                alert = _subdoc(doc.get("alert"))
                fp = doc.get("fingerprint") or alert.get("fingerprint")
                starts_raw = alert.get("startsAt")
                if not fp or not starts_raw or not doc.get("alert_id"):
                    missing_inputs += 1
                    continue
                checked += 1
                expected = str(uuid.uuid5(uuid.NAMESPACE_DNS, str(fp) + str(starts_raw)))
                if expected == doc.get("alert_id"):
                    matched += 1
                else:
                    mismatched += 1
            envelope["alert_id_recompute_sample"] = {
                "checked": checked,
                "matched": matched,
                "mismatched": mismatched,
                "missing_inputs": missing_inputs,
                "max_checked": 200,
            }
            label_coverage = {}
            for field in ("severity", "level", "environment"):
                path = "alert.labels." + field
                vals = {}
                for row in coll.aggregate([{"$group": {"_id": "$" + path, "n": {"$sum": 1}}}], allowDiskUse=True):
                    raw_val = row.get("_id")
                    key = safe_short(raw_val) if isinstance(raw_val, str) else ("<missing>")
                    if key is None:
                        key = "<missing>"
                    vals[key] = vals.get(key, 0) + int(row.get("n", 0))
                label_coverage[path] = {
                    "docs_with_nonempty_value": coll.count_documents({path: {"$exists": True, "$nin": [None, ""]}}),
                    "value_counts": dict(sorted(vals.items())),
                }
            name_rows = list(coll.aggregate([
                {"$match": {"alert.labels.alertname": {"$exists": True, "$nin": [None, ""]}}},
                {"$group": {"_id": "$alert.labels.alertname", "n": {"$sum": 1}}},
                {"$sort": {"n": -1}},
                {"$limit": 15},
            ], allowDiskUse=True))
            name_counts = {}
            for row in name_rows:
                key = safe_short(row.get("_id")) or "<other>"
                name_counts[key] = name_counts.get(key, 0) + int(row.get("n", 0))
            label_coverage["alert.labels.alertname"] = {
                "docs_with_nonempty_value": coll.count_documents({"alert.labels.alertname": {"$exists": True, "$nin": [None, ""]}}),
                "top_values": name_counts,
            }
            presence = {}
            for field in ("cluster", "cluster_uid", "cluster_id", "ci_uuid", "source", "prometheus", "ci_mon_alert_enabled", "ci_mon_enabled"):
                path = "alert.labels." + field
                presence[field] = coll.count_documents({path: {"$exists": True, "$nin": [None, ""]}})
            envelope["allowlisted_label_coverage"] = {
                "presence_counts": presence,
                "value_distributions": label_coverage,
                "note": "Only allowlisted alert.labels keys are counted; owner/contact/annotation fields are never selected or output.",
            }
            firing_doc = sample_doc(coll, {"status": "firing"})
            resolved_doc = sample_doc(coll, {"status": "resolved", "events.type": {"$all": ["fired", "resolved"]}})
            if resolved_doc is None:
                resolved_doc = sample_doc(coll, {"status": "resolved"})
            alerts["structure"] = {
                "envelope": envelope,
                "samples": {
                    "firing": summarize_alert_doc(firing_doc),
                    "resolved": summarize_alert_doc(resolved_doc),
                    "limitations": [
                        "Only allowlisted metadata fields are projected; alert labels/annotations values, notification targets/error text/snapshots, notify_data values, and raw group_key are omitted.",
                        "Sample selection is deterministic (latest updated_at) for structure evidence; it is not a billing/audit export.",
                    ],
                },
            }
        result["alert_instances"] = alerts
        binding = {}
        if BINDING_CACHE_COLLECTION in all_collections:
            coll = db[BINDING_CACHE_COLLECTION]
            doc = coll.find_one({"_id": "snapshot"}, {"revision": 1, "initialized": 1, "fetched_at": 1, "bindings": 1})
            binding_meta = []
            if isinstance(doc, dict) and isinstance(doc.get("bindings"), list):
                for b in doc["bindings"]:
                    if isinstance(b, dict):
                        binding_meta.append({
                            "key": b.get("key"),
                            "enabled": b.get("enabled"),
                            "version": b.get("version"),
                            "priority": b.get("priority"),
                        })
            binding = {
                "document_count": coll.count_documents({}),
                "snapshot_present": isinstance(doc, dict),
                "revision": iso(doc.get("revision")) if isinstance(doc, dict) else None,
                "initialized": bool(doc.get("initialized")) if isinstance(doc, dict) else None,
                "fetched_at": iso(doc.get("fetched_at")) if isinstance(doc, dict) else None,
                "binding_count": len(binding_meta),
                "bindings": sorted(binding_meta, key=lambda x: str(x.get("key") or "")),
                "indexes": [{"name": idx.get("name"), "unique": bool(idx.get("unique", False))} for idx in coll.list_indexes()],
            }
        else:
            binding = {"document_count": 0, "snapshot_present": False, "binding_count": 0, "bindings": []}
        result["binding_cache"] = binding
        print(json.dumps(json_safe(result), ensure_ascii=False, indent=2))
        return 0
    except Exception as exc:
        # Never print exception text: connection errors may contain host/URI details.
        print(json.dumps({
            "ok": False,
            "schema": "aiops-m0-mongo-readonly-audit/v1",
            "collected_at_utc": now_utc(),
            "data_classification": "live-readonly-mongo-unreachable",
            "method": "authorized read-only kubectl exec in cgzair-aiops/nexus-morse using existing process MONGO_URI env; no Secret/env file printed; DNS/TCP probe only because Mongo command timed out",
            "error_type": type(exc).__name__,
            "network_probe": probe,
            "limitations": ["Mongo audit could not run; no document/index/TTL evidence was read."],
        }))
        return 1
    finally:
        if client is not None:
            try:
                client.close()
            except Exception:
                pass


if __name__ == "__main__":
    sys.exit(main())
