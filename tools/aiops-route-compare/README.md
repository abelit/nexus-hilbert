# AIOps M1.5 offline Alertmanager route compare

Offline-only helper for M1.5 preparation. It never contacts Kubernetes,
Alertmanager, Prometheus, or Morton/Morse; it reads sanitized YAML/JSON/JSONL
files and writes a deterministic JSON report with exit code `1` on any
invariant violation.

```bash
# Synthetic M0 replay rules (219 rules × firing/resolved + 2 missing/unknown probes)
go run ./tools/aiops-route-compare \
  --config docs/superpowers/specs/2026-12-30-aiops-m0-route-config-sanitized.yaml \
  --replay docs/superpowers/specs/2026-12-30-aiops-m0-replay-rule-matrix.json \
  --out /tmp/m15-route-report.json

# M0 route-hit-set 189-row baseline grid (also checks exact route index)
go run ./tools/aiops-route-compare \
  --config docs/superpowers/specs/2026-12-30-aiops-m0-route-config-sanitized.yaml \
  --route-hit-set docs/superpowers/specs/2026-12-30-aiops-m0-route-hit-set.csv

# Optional real/sanitized final labels as JSONL: {"name","labels":{"severity":"critical"}}
go run ./tools/aiops-route-compare --config <sanitized-am.yaml> --labels final-labels.jsonl

# Optional scenario JSON with silence/inhibition/recovery steps
go run ./tools/aiops-route-compare --config <sanitized-am.yaml> --replay <replay.json> --scenario <scenario.json>

# Write sanitized candidate receiver/route fragment (placeholders only, not a secret)
go run ./tools/aiops-route-compare --config <sanitized-am.yaml> --labels final-labels.jsonl \
  --write-fragment /tmp/alertmanager-shadow-fragment.yaml
```

## Candidate routes

The candidate inserts two sibling routes at the top of `route.routes`, both
with `continue: true`:

- `hilbert-shadow-business`: `severity=~"disaster|critical|important|warning|info"`
- `hilbert-shadow-control`: `severity="none"`

Both candidate receivers set `send_resolved: true`. Original routes and
receivers are not modified. Because Alertmanager only uses a parent route's
receiver when no child route matches, the candidate requires the original
config to keep a catch-all child route for every alert that can match shadow
routes (the live M0 config has route #7 catch-all). The tool reports a
violation if the original root fallback would change.

The tool checks that for every input label set:

1. Before/after original delivery, route path, grouping key, group timings and
   `send_resolved` are identical (route indices are normalized for the two
   prepended routes).
2. Only the expected shadow receiver is added (business five-level or
   `severity="none"` control; missing/unknown severity adds none).
3. Optional replay baseline expectations (`expected_route_receiver`) and
   route-hit-set expected route indexes still match.
4. Optional scenario steps keep silence/inhibition suppression and recovery
   delivery unchanged for original receivers and add shadow receivers only
   where allowed.

## Limits

- Synthetic M0 labels are not "real final labels"; real evidence requires an
  authorized sanitized read-only export passed via `--labels`/`--scenario`.
- The scenario evaluator models Alertmanager `resolve_timeout` auto-resolve,
  HA persistence, Alertmanager restarting with emptyDir silences, and full
  inhibition edge timing only approximately; it proves route-config invariants,
  not live delivery.
- The tool never reads or writes Kubernetes Secrets and never prints tokens.
