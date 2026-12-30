#!/usr/bin/env python3
"""Collect sanitized read-only cluster metadata for G-16/G-18 evidence.

Reads Kubernetes metadata only (workloads, RBAC rules, storage, scheduling
objects, network policy counts). Never reads Secret contents, env values,
credential references, host paths, node names, or raw object specs.
"""
import argparse
import collections
import datetime
import json
import pathlib
import re
import subprocess
import sys

NAMESPACE = "cgzair-aiops"
DEFAULT_OUT = "docs/superpowers/evidence/m1.5/g-16-g-18-cluster-metadata.json"
SAFE_NAME_RE = re.compile(r"^[A-Za-z0-9_.:-]{1,253}$")
SAFE_LABEL_RE = re.compile(r"^[A-Za-z0-9_.:/*-]{1,100}$")


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def safe_name(value):
    if isinstance(value, str) and SAFE_NAME_RE.fullmatch(value):
        return value
    if value is None:
        return None
    return "<other>"


def safe_label(value):
    if isinstance(value, str) and SAFE_LABEL_RE.fullmatch(value):
        return value
    if value is None:
        return None
    return "<other>"


def run_json(args, timeout=30):
    proc = subprocess.run(["kubectl", *args, "-o", "json"], capture_output=True, text=True, timeout=timeout)
    if proc.returncode != 0:
        return None, (proc.stderr.strip().splitlines()[-1] if proc.stderr.strip() else "kubectl failed")[:180]
    try:
        return json.loads(proc.stdout), None
    except json.JSONDecodeError as exc:
        return None, str(exc)[:150]


def list_items(kind, namespace=NAMESPACE):
    args = ["get", kind]
    if namespace:
        args += ["-n", namespace]
    data, err = run_json(args)
    if err:
        return None, err
    return data.get("items", []), None


def summarize_security_context(spec):
    containers = [c for c in (spec.get("containers") or []) + (spec.get("initContainers") or []) if isinstance(c, dict)]
    pod_sec = spec.get("securityContext") if isinstance(spec.get("securityContext"), dict) else {}
    non_root = read_only = no_escalation = privileged = False
    for c in containers:
        sc = c.get("securityContext") if isinstance(c.get("securityContext"), dict) else {}
        if sc.get("runAsNonRoot") is True:
            non_root += 1
        if sc.get("readOnlyRootFilesystem") is True:
            read_only += 1
        if sc.get("allowPrivilegeEscalation") is False:
            no_escalation += 1
        if sc.get("privileged") is True:
            privileged += 1
    return {
        "pod_run_as_non_root": pod_sec.get("runAsNonRoot") if isinstance(pod_sec.get("runAsNonRoot"), bool) else None,
        "pod_seccomp_profile_type": (pod_sec.get("seccompProfile") or {}).get("type") if isinstance(pod_sec.get("seccompProfile"), dict) else None,
        "container_count": len(containers),
        "containers_run_as_non_root": non_root,
        "containers_read_only_root_fs": read_only,
        "containers_allow_privilege_escalation_false": no_escalation,
        "containers_privileged_true": privileged,
        "automount_service_account_token": spec.get("automountServiceAccountToken") if isinstance(spec.get("automountServiceAccountToken"), bool) else None,
        "service_account_name": safe_name(spec.get("serviceAccountName")),
    }


def collect_workloads():
    out = {}
    for kind in ("deployments", "statefulsets", "daemonsets"):
        items, err = list_items(kind)
        if err:
            out[kind] = {"error": err}
            continue
        rows = []
        for item in items:
            meta = item.get("metadata") or {}
            spec = item.get("spec") or {}
            template = spec.get("template") or {}
            pod_spec = template.get("spec") or {}
            rows.append({
                "name": safe_name(meta.get("name")),
                "replicas_desired": spec.get("replicas") if isinstance(spec.get("replicas"), int) else None,
                "security": summarize_security_context(pod_spec),
            })
        out[kind] = {"count": len(rows), "items": sorted(rows, key=lambda x: str(x.get("name")))}
    return out


def summarize_rules(rules):
    verbs = set()
    resources = set()
    api_groups = set()
    has_secret_get_list_watch = False
    has_secret_any = False
    has_wildcard = False
    for rule in rules or []:
        if not isinstance(rule, dict):
            continue
        for verb in rule.get("verbs") or []:
            if isinstance(verb, str):
                verbs.add(verb)
        for resource in rule.get("resources") or []:
            if isinstance(resource, str):
                resources.add(resource)
                if resource == "secrets":
                    has_secret_any = True
                if resource in ("secrets", "*"):
                    if any(v in ("get", "list", "watch", "*") for v in (rule.get("verbs") or [])):
                        has_secret_get_list_watch = True
        for group in rule.get("apiGroups") or []:
            if isinstance(group, str):
                api_groups.add(group)
        if "*" in (rule.get("verbs") or []) or "*" in (rule.get("resources") or []):
            has_wildcard = True
    return {
        "rule_count": len(rules or []),
        "verbs": sorted(safe_label(v) or "<other>" for v in verbs),
        "resources": sorted(safe_label(r) or "<other>" for r in resources),
        "api_group_count": len(api_groups),
        "has_secret_resource": has_secret_any,
        "has_secret_get_list_watch": has_secret_get_list_watch,
        "has_wildcard": has_wildcard,
    }


def collect_rbac():
    out = {"clusterrolebindings_for_namespace_sa": [], "rolebindings": [], "service_accounts": []}
    binds, err = list_items("clusterrolebindings", namespace=None)
    if err:
        out["clusterrolebindings_for_namespace_sa"] = {"error": err}
    else:
        for binding in binds:
            subjects = [
                s for s in binding.get("subjects") or []
                if isinstance(s, dict) and s.get("kind") == "ServiceAccount" and s.get("namespace") == NAMESPACE
            ]
            if not subjects:
                continue
            role_ref = binding.get("roleRef") or {}
            role_name = role_ref.get("name")
            role_kind = role_ref.get("kind")
            rules = []
            if role_kind == "ClusterRole" and safe_name(role_name):
                data, role_err = run_json(["get", "clusterrole", role_name])
                if not role_err and isinstance(data, dict):
                    rules = data.get("rules") or []
            out["clusterrolebindings_for_namespace_sa"].append({
                "binding": safe_name((binding.get("metadata") or {}).get("name")),
                "role_ref_kind": role_kind if role_kind in ("ClusterRole", "Role") else "<other>",
                "role_ref_name": safe_name(role_name),
                "subject_service_accounts": sorted({safe_name(s.get("name")) or "<other>" for s in subjects}),
                "rules": summarize_rules(rules),
            })
    rbs, err = list_items("rolebindings")
    if err:
        out["rolebindings"] = {"error": err}
    else:
        rows = []
        for rb in rbs:
            meta = rb.get("metadata") or {}
            role_ref = rb.get("roleRef") or {}
            rules = []
            if role_ref.get("kind") == "Role" and safe_name(role_ref.get("name")):
                data, role_err = run_json(["get", "role", role_ref.get("name"), "-n", NAMESPACE])
                if not role_err and isinstance(data, dict):
                    rules = data.get("rules") or []
            rows.append({
                "name": safe_name(meta.get("name")),
                "role_ref_kind": role_ref.get("kind") if role_ref.get("kind") in ("ClusterRole", "Role") else "<other>",
                "role_ref_name": safe_name(role_ref.get("name")),
                "subject_count": len(rb.get("subjects") or []),
                "rules": summarize_rules(rules) if rules else None,
            })
        out["rolebindings"] = {"count": len(rows), "items": sorted(rows, key=lambda x: str(x.get("name")))}
    sas, err = list_items("serviceaccounts")
    if err:
        out["service_accounts"] = {"error": err}
    else:
        out["service_accounts"] = sorted(safe_name((sa.get("metadata") or {}).get("name")) for sa in sas)
    return out


def collect_storage_and_scheduling():
    out = {}
    for kind in ("networkpolicies", "poddisruptionbudgets", "horizontalpodautoscalers", "cronjobs", "jobs", "volumesnapshots.snapshot.storage.k8s.io"):
        items, err = list_items(kind)
        if err:
            out.setdefault("object_errors", {})[kind] = err
            continue
        key = kind.split(".")[0]
        rows = []
        for item in items:
            meta = item.get("metadata") or {}
            spec = item.get("spec") or {}
            rows.append({
                "name": safe_name(meta.get("name")),
                "schedule": spec.get("schedule") if kind == "cronjobs" else None,
                "suspend": spec.get("suspend") if isinstance(spec.get("suspend"), bool) else None,
                "min_replicas": spec.get("minReplicas") if isinstance(spec.get("minReplicas"), int) else None,
                "max_replicas": spec.get("maxReplicas") if isinstance(spec.get("maxReplicas"), int) else None,
            })
        out[key] = {"count": len(rows), "items": sorted(rows, key=lambda x: str(x.get("name")))}
    pvcs, err = list_items("pvc")
    if err:
        out["pvc"] = {"error": err}
    else:
        rows = []
        for pvc in pvcs:
            meta = pvc.get("metadata") or {}
            spec = pvc.get("spec") or {}
            status = pvc.get("status") or {}
            capacity = (status.get("capacity") or {})
            rows.append({
                "name": safe_name(meta.get("name")),
                "phase": status.get("phase"),
                "storage_class": safe_name(spec.get("storageClassName")),
                "access_modes": sorted(spec.get("accessModes") or []),
                "volume_mode": spec.get("volumeMode"),
                "capacity_storage": capacity.get("storage") if isinstance(capacity.get("storage"), str) else None,
                "has_bound_volume": bool(spec.get("volumeName")),
            })
        out["pvc"] = {"count": len(rows), "items": sorted(rows, key=lambda x: str(x.get("name")))}
    pvs, err = list_items("pv", namespace=None)
    if err:
        out["pv"] = {"error": err}
    else:
        rows = []
        for pv in pvs:
            meta = pv.get("metadata") or {}
            spec = pv.get("spec") or {}
            status = pv.get("status") or {}
            capacity = spec.get("capacity") or {}
            rows.append({
                "name": safe_name(meta.get("name")),
                "phase": status.get("phase"),
                "storage_class": safe_name(spec.get("storageClassName")),
                "reclaim_policy": spec.get("persistentVolumeReclaimPolicy"),
                "volume_mode": spec.get("volumeMode"),
                "access_modes": sorted(spec.get("accessModes") or []),
                "capacity_storage": capacity.get("storage") if isinstance(capacity.get("storage"), str) else None,
                "has_local_or_host_path": bool(spec.get("hostPath")) or "local" in spec,
            })
        out["pv"] = {"count": len(rows), "items": sorted(rows, key=lambda x: str(x.get("name")))}
    scs, err = list_items("storageclasses", namespace=None)
    if err:
        out["storageclasses"] = {"error": err}
    else:
        rows = []
        for sc in scs:
            meta = sc.get("metadata") or {}
            rows.append({
                "name": safe_name(meta.get("name")),
                "provisioner": safe_name(sc.get("provisioner")),
                "reclaim_policy": sc.get("reclaimPolicy"),
                "volume_binding_mode": sc.get("volumeBindingMode"),
                "allow_volume_expansion": sc.get("allowVolumeExpansion") if isinstance(sc.get("allowVolumeExpansion"), bool) else None,
            })
        out["storageclasses"] = {"count": len(rows), "items": sorted(rows, key=lambda x: str(x.get("name")))}
    return out


def collect_kps_volume_types():
    out = {}
    for kind in ("pods",):
        items, err = list_items(kind)
        if err:
            out[kind] = {"error": err}
            continue
        rows = []
        for pod in items:
            meta = pod.get("metadata") or {}
            name = safe_name(meta.get("name"))
            if not name or not (name.startswith("alertmanager-") or name.startswith("prometheus-")):
                continue
            spec = pod.get("spec") or {}
            volume_types = sorted({
                next((k for k in (v or {}).keys() if k != "name"), "unknown")
                for v in (spec.get("volumes") or []) if isinstance(v, dict)
            })
            rows.append({"name": name, "volume_types": volume_types})
        out[kind] = sorted(rows, key=lambda x: x["name"])
    return out


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", default=DEFAULT_OUT)
    args = parser.parse_args()
    result = {
        "ok": True,
        "schema": "aiops-m0-cluster-metadata-readonly/v1",
        "data_classification": "live-readonly-sanitized-kubernetes-metadata",
        "collected_at_utc": utc_now(),
        "method": "read-only kubectl get JSON metadata; only counts, names/roles, security-context booleans, storage classes/capacities and volume types stored; no Secret contents/env values/host paths/node names/raw specs",
        "limitations": [
            "Metadata inventory supports G-16/G-18 review only; it is not a backup/restore drill, RBAC review sign-off, or security exception.",
            "PV/PVC inventory excludes paths and node names by design.",
        ],
        "workloads": collect_workloads(),
        "rbac": collect_rbac(),
        "storage_and_scheduling": collect_storage_and_scheduling(),
        "kps_volume_types": collect_kps_volume_types(),
    }
    out_path = pathlib.Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"ok": True, "out": str(out_path)}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
