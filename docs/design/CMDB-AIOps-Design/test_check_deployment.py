"""Synthetic regression cases for the offline deployment reader."""
import json
import unittest
from datetime import datetime, timezone

from check_deployment import BASE, check_catalog, connected, path_exists, project


class DeploymentCheck(unittest.TestCase):
    def setUp(self):
        self.doc = json.loads((BASE / "model-relations.json").read_text())
        self.rules = {r["key"]: r for r in self.doc["target_patterns"]}
        self.now = datetime(2026, 12, 25, tzinfo=timezone.utc)
        self.fact = dict(tenant_id="a", source="fixture", evidence_id="observation-1",
                         observed_at="2026-12-24T23:59:00Z", valid_from="2026-12-24T23:50:00Z",
                         valid_to="2026-12-25T00:01:00Z", src_ci_id=1, dst_ci_id=2)

    def test_all_projection_contracts(self):
        count = 0
        for k, rule in self.rules.items():
            if rule["action"] != "拟增投影":
                continue
            count += 1
            nodes = {"1": ("61", {"model": rule["src"]}), "2": ("61", {"model": rule["dst"]})}
            row = dict(self.fact, rule=k, consumer_group="workers")
            self.assertEqual(project(self.rules, nodes, [row], self.now)[k], {("1", "2")})
        self.assertEqual(count, 62)

    def test_evidence_boundaries(self):
        nodes = {"1": ("61", {"model": "monitor_target"}), "2": ("61", {"model": "host"}),
                 "3": ("61", {"model": "cluster"}), "4": ("62", {"model": "host"})}
        row = dict(self.fact, rule="R119")
        expired = dict(row, valid_to="2026-12-25T00:00:00Z")
        self.assertFalse(project(self.rules, nodes, [expired], self.now))
        for change in (dict(dst_ci_id=4), dict(dst_ci_id=3), dict(source=""),
                       dict(rule="R011"), dict(dst_ci_id=3, rule="R151")):
            with self.assertRaises(ValueError):
                project(self.rules, nodes, [row, dict(row, **change)], self.now)

    def test_shared_identity_and_reverse_traversal(self):
        one, two = ("svc", "R011", "dg"), ("dg", "R012", "si")
        data = {one: {("a", "b")}, two: {("d", "c")}}
        self.assertFalse(connected(set(data), data))
        self.assertFalse(path_exists("svc R011 dg R012 si", data))
        data[two].add(("b", "c"))
        self.assertTrue(path_exists("si -R012 dg -R011 svc", data))
        self.assertTrue(connected(set(data), data))

    def test_catalog_cannot_install_projections(self):
        catalog = json.loads((BASE.parents[2] / "internal/cmdb/biz/citype/aiops_catalog.json").read_text())
        check_catalog(self.doc, catalog)
        catalog["rules"][0]["id"] = "R119"
        with self.assertRaises(ValueError):
            check_catalog(self.doc, catalog)


if __name__ == "__main__":
    unittest.main()
