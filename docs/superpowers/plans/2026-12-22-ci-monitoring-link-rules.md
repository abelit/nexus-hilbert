# CI Monitoring Link Rules Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Allow multiple ordered, attribute-conditioned monitoring links per CI type, with selectable mapping sources/targets and fixed Grafana variable values.

**Architecture:** Extend `ci_monitoring_links` with `priority` + `conditions_json` and drop the `(provider, ci_type_id)` unique index. Resolution picks the first enabled matching link (priority asc, default last). The editor loads attribute / dashboard-variable / Prometheus-label options from existing CMDB API and two new admin option endpoints.

**Tech Stack:** Go (chi, GORM, sqlite test store), React + TypeScript + Vitest/MSW, Base UI `Autocomplete`.

**Spec:** `docs/superpowers/specs/2026-12-22-ci-monitoring-link-rules-design.md`

## Global Constraints

- Conditions match CI instance attributes only; missing attribute is false for every op.
- Empty condition list = default fallback; at most one default per `(provider, ci_type_id)`.
- Fixed variables apply to Grafana `VarMapping` (`{value, var_name}`), emitted as `var-<name>=<value>`.
- Keep existing HTTP response shapes and legacy `PUT/DELETE /ci-links/{provider}/{typeId}` routes working on the default link.
- User-facing copy via `tr('中文', 'English')`; reuse existing UI components and `.og-*` styles.

## Review Focus

- A CI whose condition attribute is absent must not match `ne`/`regex` rules.
- Existing rows after migration (empty `conditions_json`, `priority` 0) must behave as default links.
- Saving two unconditional links for one type must fail with a validation error.
- Fixed variable with empty value must be rejected, and target suggestions failing must not block manual text entry.
- Legacy default-link PUT must preserve conditional siblings.

---

### Task 1: Model, migration, and store

**Files:** `internal/manager/model/ciobs/model.go`, `internal/manager/data/ciobs/store/{migrate.go,repo.go,repo_test.go}`

- [ ] Add `Priority int` (`priority`, `not null;default:100`), `ConditionsJSON string` (`conditions_json`, `type:text`), index tags; drop unique index tag.
- [ ] `Migrate` drops `uniq_ciobs_provider_type` when present before `AutoMigrate`.
- [ ] Repo: `List`, `ListByType(ctx, provider, typeID)`, `GetByID(ctx, id)`, `Create(ctx, link)`, `Update(ctx, link)`, `DeleteByID(ctx, id)`, plus legacy `UpsertDefault`/`DeleteDefault` for unconditional links.
- [ ] Tests: migration drops unique index and allows two links of one type; CRUD by id; legacy upsert keeps `created_at` and only touches the default row.

### Task 2: Biz rules, validation, resolution, preview

**Files:** `internal/manager/biz/ciobs/{usecase.go,connections.go,usecase_test.go}`

- [ ] Types: `Condition{Attribute,Op,Value}`, `VarMapping{CIAttribute,Value,VarName}`, `LinkInput{...,Priority,Conditions}`, `LinkView{ID,...,Priority,Conditions}`, `PreviewResult{...,ConditionMatched}`.
- [ ] `SaveLink` (create by id 0), `UpdateLink(id)`, `DeleteLink(id)`, legacy `SaveDefaultLink`/`DeleteDefaultLink`; validation rules from spec incl. regex compile and single-default check.
- [ ] Resolution helper `resolveLink(links, ci.Values)` sorted `(conditional first, priority asc, id asc)`; `conditionsMatch`; use in `GrafanaForCI`/`PromAlertsForCI` returning `no_matching_link` when enabled links exist but none match.
- [ ] `varsFrom` supports fixed `Value`.
- [ ] `DashboardVars(ctx, connectionID, uid)` (Grafana JSON `templating.list[].name`) and `PromLabels(ctx, connectionID)`; extend `PromAlerts` interface with `Labels(ctx)`.
- [ ] Tests for every rule.

### Task 3: Promquery labels, wiring, HTTP routes

**Files:** `internal/pkg/promquery/{client.go,client_test.go}`, `internal/manager/server/ciobs/{http.go,http_test.go}`, `cmd/nexus-hilbert/bootstrap_ciobs.go`

- [ ] Add `Client.Labels(ctx)` calling `/api/v1/labels`.
- [ ] Wire global dashboard reader into ciobs usecase from `settings.grafanaSvc`.
- [ ] HTTP: `POST /ci-links`, `PUT/DELETE /ci-links/{id}`, keep legacy routes, add `GET /ci-links/options/grafana-vars` and `GET /ci-links/options/prom-labels`; audit includes link id.
- [ ] Update/add HTTP tests.

### Task 4: Frontend settings UI

**Files:** `web/src/api/ciMonitoring.ts`, `web/src/pages/settings/CIMonitoring.tsx`, `web/src/pages/settings/CIMonitoring.test.tsx`

- [ ] Types/functions: link `id/priority/conditions`, `value` on `VarMapping`; `createCILink`, `updateCILink`, `deleteCILink(id)`, options fetchers; keep/create via CMDB `listTypeAttributes`.
- [ ] Links table: key by `id`, condition/priority summary, delete by id.
- [ ] `LinkDialog`: priority input, condition editor, Grafana var mapping source mode (attribute/fixed) + source/target Autocomplete, Prometheus label target Autocomplete, preview `condition_matched`.
- [ ] Update MSW tests.

### Task 5: Monitoring tab hint + verification

**Files:** `web/src/cmdb/components/instance-detail/{CIMonitoringTab.tsx,CIMonitoringTab.test.tsx}`

- [ ] Show no-match hint for `reason === 'no_matching_link'`.
- [ ] Run `go test -race` on affected packages, `make arch-lint`, `npm test -- CIMonitoring`, `npm run build`, `npm run lint`; browser screenshots if feasible.
