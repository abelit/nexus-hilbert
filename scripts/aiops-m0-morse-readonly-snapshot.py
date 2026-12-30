#!/usr/bin/env python3
"""Collect sanitized read-only Morse HTTP/log evidence for M0/M1.5 gates.

This script never reads Kubernetes Secrets, pod environment variables, the
local Morse .env, or Mongo credentials. It only:
- calls Morse public health/version endpoints through a short-lived kubectl
  service port-forward (including an unauthenticated 401 probe of the read-only
  bindings status endpoint);
- aggregates selected log line categories from `kubectl logs` in memory and
  writes counts only (never raw log lines, alert payloads, emails, names, or
  tokens).
"""
import argparse
import collections
import datetime
import json
import os
import re
import socket
import subprocess
import sys
import urllib.error
import urllib.request

NAMESPACE = "cgzair-aiops"
SERVICE = "svc/nexus-morse"
DEPLOYMENT = "deploy/nexus-morse"


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def free_port():
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


class PortForward:
    def __init__(self, port):
        self.port = port
        self.proc = None

    def start(self):
        self.proc = subprocess.Popen(
            ["kubectl", "-n", NAMESPACE, "port-forward", "--address", "127.0.0.1", SERVICE, f"{self.port}:8062"],
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
        )
        import time
        deadline = time.time() + 10
        while time.time() < deadline:
            if self.proc.poll() is not None:
                raise RuntimeError("morse port-forward exited early")
            try:
                with socket.create_connection(("127.0.0.1", self.port), timeout=0.3):
                    return
            except OSError:
                time.sleep(0.2)
        self.stop()
        raise RuntimeError("morse port-forward timed out")

    def stop(self):
        if self.proc is not None:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=5)
            except Exception:
                self.proc.kill()
            self.proc = None


def http_get(port, path, timeout=10):
    req = urllib.request.Request(f"http://127.0.0.1:{port}{path}", method="GET")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            body = resp.read(256).decode("utf-8", "replace")
            return resp.status, body
    except urllib.error.HTTPError as exc:
        body = exc.read(256).decode("utf-8", "replace")
        return exc.code, body
    except Exception as exc:
        return 0, type(exc).__name__


def collect_public_http():
    port = free_port()
    tunnel = PortForward(port)
    try:
        tunnel.start()
        out = {}
        status, body = http_get(port, "/api/v1/healthy")
        healthy = {"http_status": status}
        if status == 200:
            try:
                healthy["status"] = json.loads(body).get("status", "")
            except json.JSONDecodeError:
                healthy["body_recorded"] = False
        out["healthy"] = healthy
        status, body = http_get(port, "/api/v1/version")
        version = {"http_status": status}
        if status == 200:
            try:
                version["version"] = json.loads(body).get("version", "")
            except json.JSONDecodeError:
                version["body_recorded"] = False
        out["version"] = version
        status, _ = http_get(port, "/api/v1/webhook/dingtalk/yida/bindings/status")
        out["bindings_status_unauthenticated"] = {
            "http_status": status,
            "body_recorded": False,
            "note": "read-scope API key is required; no credential was read or used",
        }
        return out
    finally:
        tunnel.stop()


def collect_log_aggregate(since="24h"):
    patterns = {
        "binding_sync_fetch_failed": "binding sync fetch failed",
        "binding_sync_save_lkg_failed": "binding sync failed to save LKG",
        "binding_sync_unexpected_error": "binding sync unexpected error",
        "binding_sync_rejected_snapshot": "binding sync rejected snapshot",
        "timeout_mentions": "timeout",
        "yida_create_failed": "创建宜搭流程实例失败",
        "save_to_db_failed": "保存数据到数据库失败",
        "unique_index_create_failed": "唯一索引创建失败",
        "unique_index_missing": "唯一索引在磁盘上不存在",
        "mongo_index_skip_unreachable": "跳过索引创建：无法连接 MongoDB",
        "index_readback_failed": "唯一索引读回校验失败",
        "index_check_completed": "索引检查完成",
    }
    proc = subprocess.run(
        ["kubectl", "logs", "-n", NAMESPACE, DEPLOYMENT, f"--since={since}"],
        capture_output=True, text=True, timeout=120,
    )
    if proc.returncode != 0:
        return {"error": proc.stderr.strip().splitlines()[-1][:180] if proc.stderr.strip() else "kubectl logs failed"}
    counts = collections.Counter()
    lkg_failure_timeout = 0
    total = 0
    for line in proc.stdout.splitlines():
        total += 1
        low = line.lower()
        for key, needle in patterns.items():
            if needle.lower() in low:
                counts[key] += 1
        if "binding sync failed to save LKG" in line and "timeout" in low:
            lkg_failure_timeout += 1
    return {
        "window": since,
        "total_log_lines": total,
        "counts": dict(sorted(counts.items())),
        "binding_sync_save_lkg_failed_timeout": lkg_failure_timeout,
        "raw_logs_stored": False,
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out-dir", default="docs/superpowers/evidence/m1.5")
    parser.add_argument("--logs-since", default="24h")
    args = parser.parse_args()
    snapshot = {
        "schema": "aiops-m0-morse-readonly-snapshot/v1",
        "data_classification": "live-readonly-sanitized-morse",
        "collected_at_utc": utc_now(),
        "method": "public Morse HTTP endpoints through short-lived kubectl port-forward plus in-memory aggregate of kubectl logs; no Secret env file credential access; no raw logs or PII stored",
        "limitations": [
            "Bindings status endpoint requires a Morse read-scope API key; unauthenticated probe records only HTTP status.",
            "Mongo index/row/TTL evidence is not collected here; requires approved read-only Mongo access.",
            "Log output is retained by the current pod/log backend window and is aggregated to counts only.",
        ],
        "http": collect_public_http(),
        "log_aggregate": collect_log_aggregate(args.logs_since),
    }
    os.makedirs(args.out_dir, exist_ok=True)
    out_path = os.path.join(args.out_dir, "g-morse-readonly-snapshot.json")
    with open(out_path, "w", encoding="utf-8") as fh:
        json.dump(snapshot, fh, ensure_ascii=False, indent=2)
        fh.write("\n")
    print(json.dumps(snapshot, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    sys.exit(main())
