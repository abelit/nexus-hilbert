#!/usr/bin/env python3
"""Read-only, sanitized Morse /bindings/status evidence collector (G-02).

Credential handling:
- The read-scope key is taken from the MORSE_READ_KEY environment variable by
  default, or from a file supplied with --key-file. It is never accepted as a
  command-line value, never printed, never written to the output JSON, and
  never stored in logs.
- Only the existing Morse read-only status endpoint is called through a
  short-lived kubectl port-forward. No writes, test-send, config changes, or
  Secret reads are performed.

If no key is available the script exits with a sanitized error and writes no
evidence file.
"""
import argparse
import datetime
import json
import os
import pathlib
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

NAMESPACE = "cgzair-aiops"
SERVICE = "svc/nexus-morse"
DEPLOYMENT = "deploy/nexus-morse"
ENDPOINT = "/api/v1/webhook/dingtalk/yida/bindings/status"
DEFAULT_OUT = "docs/superpowers/evidence/m1.5/g-02-morse-bindings-status.json"
BINDING_KEYS = ("key", "enabled", "version", "priority")


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def free_port():
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


class PortForward:
    def __init__(self, port, namespace=NAMESPACE, service=SERVICE):
        self.port = port
        self.namespace = namespace
        self.service = service
        self.proc = None

    def start(self):
        self.proc = subprocess.Popen(
            ["kubectl", "-n", self.namespace, "port-forward", "--address", "127.0.0.1", self.service, f"{self.port}:8062"],
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
        )
        deadline = time.time() + 10
        while time.time() < deadline:
            if self.proc.poll() is not None:
                raise RuntimeError("port-forward exited early")
            try:
                with socket.create_connection(("127.0.0.1", self.port), timeout=0.3):
                    return
            except OSError:
                time.sleep(0.2)
        self.stop()
        raise RuntimeError("port-forward timed out")

    def stop(self):
        if self.proc is not None:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=5)
            except Exception:
                self.proc.kill()
            self.proc = None


def _clean_bindings(bindings):
    out = []
    if not isinstance(bindings, list):
        return out
    for item in bindings:
        if not isinstance(item, dict):
            continue
        out.append({k: item.get(k) for k in BINDING_KEYS})
    return sorted(out, key=lambda b: str(b.get("key") or ""))


def sanitize_status_response(body, http_status, captured_at, credential_source):
    """Project only the binding status metadata fields; drop everything else."""
    result = {
        "ok": False,
        "schema": "aiops-m0-morse-bindings-status-readonly/v1",
        "captured_at_utc": captured_at,
        "data_classification": "live-readonly-sanitized-morse-status",
        "http_status": http_status,
        "credential_source": credential_source,
        "credential_printed": False,
        "request_headers_recorded": False,
        "raw_response_stored": False,
        "method": "authorized read-only GET of Morse /bindings/status using a caller-provided read-scope key in memory; no Kubernetes Secret or Morse env-file reads by this script; only source/revision/initialized/fetched_at/bindings metadata projected; no definitions/PII/credentials stored",
    }
    if http_status != 200:
        result["error"] = "non_200_status"
        details = None
        if isinstance(body, dict) and isinstance(body.get("detail"), str):
            details = body["detail"][:200]
        if details:
            result["error_detail"] = details
        return result
    if not isinstance(body, dict):
        result["error"] = "non_object_response"
        return result
    result["response_status"] = body.get("status")
    result["response_code"] = body.get("code")
    data = body.get("data")
    if not isinstance(data, dict):
        result["error"] = "missing_data_object"
        return result
    result["data"] = {
        "source": data.get("source"),
        "revision": data.get("revision"),
        "initialized": data.get("initialized"),
        "fetched_at": data.get("fetched_at"),
        "bindings": _clean_bindings(data.get("bindings")),
    }
    result["ok"] = True
    return result


def _hilbert_view(snapshot):
    if not isinstance(snapshot, dict):
        return None
    ab = snapshot.get("alert_bindings")
    if not isinstance(ab, dict):
        return None
    meta = ab.get("meta") if isinstance(ab.get("meta"), list) else []
    meta0 = meta[0] if meta and isinstance(meta[0], dict) else {}
    bindings = []
    for b in ab.get("bindings") or []:
        if isinstance(b, dict):
            bindings.append({
                "key": b.get("key"),
                "enabled": b.get("enabled"),
                "version": b.get("active_version"),
                "priority": b.get("priority"),
            })
    return {
        "revision": meta0.get("revision"),
        "initialized": meta0.get("initialized"),
        "bindings": _clean_bindings(bindings),
    }


def _mongo_view(snapshot):
    if not isinstance(snapshot, dict):
        return None
    bc = snapshot.get("binding_cache")
    if not isinstance(bc, dict):
        return None
    return {
        "revision": bc.get("revision"),
        "initialized": bc.get("initialized"),
        "fetched_at": bc.get("fetched_at"),
        "bindings": _clean_bindings(bc.get("bindings")),
    }


def _timestamp(value):
    if not value:
        return None
    text = str(value).strip()
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    try:
        dt = datetime.datetime.fromisoformat(text)
    except ValueError:
        return None
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=datetime.timezone.utc)
    return dt.astimezone(datetime.timezone.utc).timestamp()


def compare_bindings(status, hilbert, mongo):
    """Compare status metadata against Hilbert active binding and Mongo LKG snapshots."""
    data = (status or {}).get("data") if isinstance(status, dict) else None
    if not isinstance(data, dict):
        data = {}
    status_view = {
        "source": data.get("source"),
        "revision": data.get("revision"),
        "initialized": data.get("initialized"),
        "fetched_at": data.get("fetched_at"),
        "bindings": _clean_bindings(data.get("bindings")),
    }
    hilbert_view = _hilbert_view(hilbert)
    mongo_view = _mongo_view(mongo)
    mismatches = []
    notes = []
    if hilbert_view is None:
        notes.append("hilbert snapshot not provided or missing alert_bindings")
    if mongo_view is None:
        notes.append("mongo snapshot not provided or missing binding_cache")
    if hilbert_view is not None:
        if status_view["revision"] != hilbert_view["revision"]:
            mismatches.append(f"revision: status={status_view['revision']!r} hilbert={hilbert_view['revision']!r}")
        if status_view["initialized"] != hilbert_view["initialized"]:
            mismatches.append(f"initialized: status={status_view['initialized']!r} hilbert={hilbert_view['initialized']!r}")
        if status_view["bindings"] != hilbert_view["bindings"]:
            mismatches.append("bindings: status != hilbert")
    if mongo_view is not None:
        if status_view["revision"] != mongo_view["revision"]:
            mismatches.append(f"revision: status={status_view['revision']!r} mongo_lkg={mongo_view['revision']!r}")
        if status_view["initialized"] != mongo_view["initialized"]:
            mismatches.append(f"initialized: status={status_view['initialized']!r} mongo_lkg={mongo_view['initialized']!r}")
        if status_view["bindings"] != mongo_view["bindings"]:
            mismatches.append("bindings: status != mongo_lkg")
    source_synced = status_view.get("source") == "synced"
    if not source_synced:
        notes.append(f"status source is {status_view.get('source')!r}, not 'synced'")
    fetched_match = None
    if status_view.get("fetched_at") and mongo_view and mongo_view.get("fetched_at"):
        status_ts = _timestamp(status_view.get("fetched_at"))
        mongo_ts = _timestamp(mongo_view.get("fetched_at"))
        if status_ts is not None and mongo_ts is not None:
            fetched_match = abs(status_ts - mongo_ts) <= 1.0
            if not fetched_match:
                notes.append("status fetched_at differs from mongo_lkg fetched_at by more than 1s")

    ordered = [{
        "integration": "status",
        "revision": status_view["revision"],
        "initialized": status_view["initialized"],
        "fetched_at": status_view["fetched_at"],
        "source": status_view["source"],
        "bindings": status_view["bindings"],
    }]
    if hilbert_view is not None:
        ordered.append({"integration": "hilbert_active", **hilbert_view})
    if mongo_view is not None:
        ordered.append({"integration": "mongo_lkg", **mongo_view})
    return {
        "metadata_parity_ok": (not mismatches) and hilbert_view is not None and mongo_view is not None,
        "source_synced": source_synced,
        "fetched_at_matches_mongo_lkg": fetched_match,
        "mismatches": mismatches,
        "notes": notes,
        "status": status_view,
        "hilbert": hilbert_view,
        "mongo_lkg": mongo_view,
        "views": ordered,
        "gate_closed": False,
        "closure_note": "Evidence only; G-02 stays pending until named sign-off and source=synced plus fresh fetched_at are reviewed.",
    }


def read_credential(key_env, key_file):
    if key_file:
        try:
            value = pathlib.Path(key_file).read_text(encoding="utf-8").strip().splitlines()[0].strip()
        except Exception:
            return None, "file_unreadable"
        return (value or None), "file"
    value = (os.environ.get(key_env) or "").strip()
    if value:
        return value, f"env:{key_env}"
    return None, "missing"


def main():
    parser = argparse.ArgumentParser(description="Read-only sanitized Morse bindings status evidence")
    parser.add_argument("--out", default=DEFAULT_OUT)
    parser.add_argument("--key-env", default="MORSE_READ_KEY")
    parser.add_argument("--key-file", default="")
    parser.add_argument("--compare-hilbert", default="")
    parser.add_argument("--compare-mongo", default="")
    parser.add_argument("--timeout", type=int, default=10)
    args = parser.parse_args()

    captured_at = utc_now()
    token, source = read_credential(args.key_env, args.key_file)
    if not token:
        print(json.dumps({
            "ok": False,
            "schema": "aiops-m0-morse-bindings-status-readonly/v1",
            "captured_at_utc": captured_at,
            "error": "missing_read_credential",
            "credential_source": source,
            "credential_printed": False,
            "note": "Provide a Morse read-scope key via MORSE_READ_KEY env or --key-file; no evidence file written.",
        }, ensure_ascii=False, indent=2))
        return 2

    port = free_port()
    tunnel = PortForward(port)
    status_code = 0
    body = None
    try:
        tunnel.start()
        req = urllib.request.Request(
            f"http://127.0.0.1:{port}{ENDPOINT}",
            headers={"Authorization": "Bearer " + token, "Accept": "application/json"},
            method="GET",
        )
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        try:
            with opener.open(req, timeout=args.timeout) as resp:
                status_code = resp.status
                raw = resp.read(1024 * 1024).decode("utf-8", "replace")
        except urllib.error.HTTPError as exc:
            status_code = exc.code
            raw = exc.read(1024 * 256).decode("utf-8", "replace")
        try:
            body = json.loads(raw) if raw else None
        except json.JSONDecodeError:
            body = None
    except Exception as exc:
        result = {
            "ok": False,
            "schema": "aiops-m0-morse-bindings-status-readonly/v1",
            "captured_at_utc": captured_at,
            "data_classification": "live-readonly-sanitized-morse-status",
            "error": type(exc).__name__,
            "credential_printed": False,
        }
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return 1
    finally:
        tunnel.stop()

    result = sanitize_status_response(body, status_code, captured_at, source)
    result["endpoint"] = ENDPOINT
    if args.compare_hilbert or args.compare_mongo:
        hilbert = None
        mongo = None
        try:
            if args.compare_hilbert:
                hilbert = json.loads(pathlib.Path(args.compare_hilbert).read_text(encoding="utf-8"))
            if args.compare_mongo:
                mongo = json.loads(pathlib.Path(args.compare_mongo).read_text(encoding="utf-8"))
            result["parity"] = compare_bindings(result, hilbert, mongo)
        except Exception as exc:
            result["parity_error"] = type(exc).__name__

    out_path = pathlib.Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if result.get("ok") else 1


if __name__ == "__main__":
    sys.exit(main())
