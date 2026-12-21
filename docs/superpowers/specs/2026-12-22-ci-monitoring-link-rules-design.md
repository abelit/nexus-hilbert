# CI Monitoring Link Rules (Multi-Link Routing, Selectable Mapping Sources, Fixed Variables)

## Goal

One CI type (e.g. `vserver`) can need different Grafana dashboards or Prometheus
label mappings for different instances (Linux vs Windows). Today
`ci_monitoring_links` holds one row per `(provider, ci_type_id)`, so this is
impossible without splitting CMDB models.

This change lets one CI type have multiple links per provider. Each link may
carry match conditions over the CI instance's attributes; links are evaluated
in priority order against the instance and the first match wins. An
unconditional link acts as the default fallback. In addition, the link
editor's mapping fields become selectable (CI attributes, dashboard variables,
Prometheus labels) and Grafana variable mappings can pass a fixed value
instead of a CI attribute (e.g. a dashboard `theme` variable set to
`dark`).

## Approaches Considered

1. **Ordered links per CI type with attribute conditions (chosen).** Remove the
   unique `(provider, ci_type_id)` constraint; add `priority` and
   `conditions_json` to links. Works uniformly for Grafana and Prometheus and
   stays backward compatible (existing rows become default links).
2. **One link with an embedded dashboard route list.** Smaller API change but
   only fits Grafana, shares connection/var mapping across routes, and would
   need a second mechanism for Prometheus.
3. **No code change: one merged Grafana dashboard switching on a variable.**
   Linux/Windows use different exporters/metric names; maintenance cost and
   still one connection per type.

## Data Model

`ci_monitoring_links` (`internal/manager/model/ciobs/model.go`):

- Keep existing columns.
- Add `priority` `int not null default 100` — lower number matches first.
- Add `conditions_json` `text` (nullable/empty string reads as `[]`; no SQL
  default so MySQL TEXT columns stay legal) — JSON array of
  `{ "attribute": string, "op": "eq"|"ne"|"regex", "value": string }`.
- Change the unique index `uniq_ciobs_provider_type (provider, ci_type_id)` to
  a non-unique index `idx_ciobs_provider_type (provider, ci_type_id)`.
- Migration (`internal/manager/data/ciobs/store/migrate.go`): before
  `AutoMigrate`, drop `uniq_ciobs_provider_type` if it exists, then run
  `AutoMigrate`. Idempotent on rerun; works on SQLite and MySQL (GORM
  migrator). Existing rows keep working as unconditional default links.

### Condition semantics

- All conditions on a link are ANDed.
- An empty condition list means "always matches" (fallback/default).
- At most one unconditional link per `(provider, ci_type_id)`; saving a second
  one is rejected with a validation error. Legacy `PUT` upserts that one.
- Evaluation uses the CI instance's `Values` flattened the same way as
  `varsFrom` (strings trimmed; arrays joined with `,`).
- Missing or empty attribute → condition is false for every operator
  (fail closed for routing; note this differs from alert label `ne` matching
  where a missing label passes).
- Operators reuse the existing matcher vocabulary: `eq`, `ne`, `regex`
  (Go `regexp`). Invalid regex is rejected at save time.

### Resolution

`GrafanaForCI` and `PromAlertsForCI` load all enabled links for
`(provider, ci.TypeID)`, sort conditional links by `(priority asc, id asc)`
with unconditional links last, and pick the first whose conditions match the
instance. If enabled links exist but none match, return
`Configured: false, Reason: "no_matching_link"` (the monitoring tab shows the
existing "not configured" empty state; add a specific hint for this reason).
`Linkage` stays type-level (any enabled link for the type).

## Mapping Model

### Grafana variable mapping

```json
{ "ci_attribute": "hostname", "var_name": "host" }
{ "value": "dark", "var_name": "theme" }
```

- Add optional `value` to `VarMapping`.
- Validation: `var_name` required; exactly one of `ci_attribute` / `value`
  non-empty (empty fixed value rejected).
- Existing stored rows (no `value`) parse unchanged.
- `varsFrom` returns the fixed value directly; the frontend URL builder is
  unchanged and still emits `var-<var_name>=<value>`.

### Prometheus label mapping

`LabelMapping` stays attribute → label; fixed label filters remain expressed by
the existing extra matchers. Prometheus links gain the same condition/priority
routing.

## API Changes

All admin endpoints under `/v1/observability`.

### Links

- `GET /ci-links?provider=` — unchanged shape `{items, total}`; each item adds
  `id`, `priority`, `conditions`. Multiple rows per `ci_type_id` are allowed.
- `POST /ci-links` (new) — body `{provider, ci_type_id, ...LinkInput}`; creates
  a link, returns `LinkView` (201).
- `PUT /ci-links/{id}` (new) — updates a link by id. `provider` / `ci_type_id`
  are immutable; `LinkView` includes `id`.
- `DELETE /ci-links/{id}` (new) — deletes by id (204).
- `PUT /ci-links/{provider}/{typeId}` and
  `DELETE /ci-links/{provider}/{typeId}` (existing) — kept as compatibility
  routes operating on the unconditional link for that type (upsert / delete;
  404 if no default link on delete). They do not touch conditional links.
- `POST /ci-links/preview?provider=` — accepts `conditions` in the body;
  response adds `condition_matched`. When conditions do not match, returns
  `matched: 0, reason: "condition_not_matched"`.
- Audit events include the link id and `ci_type_id`.

`LinkInput` adds `priority` and `conditions`; `LinkView` adds `id`, `priority`,
`conditions`. Existing fields and response keys stay unchanged.

### Selection options

Two new admin read endpoints, used only by the settings editor. Both follow
the house `{items, total}` shape with string items, and both fail with a
readable error when the connection is disabled/missing; the UI falls back to
free text on failure.

- `GET /ci-links/options/grafana-vars?connection_id=&uid=` — fetches the
  dashboard from the chosen connection (internal → global Grafana service
  `FetchDashboardJSON`; external → decrypted credentials + `pkg/grafana`
  `FetchDashboard`) and returns `templating.list[].name` (deduped, sorted).
- `GET /ci-links/options/prom-labels?connection_id=` — returns label names
  from Prometheus `/api/v1/labels` (new `Labels(ctx)` method on
  `pkg/promquery.Client`, wired for internal resolver client and external
  connection client).

CI attribute options need no new manager endpoint: the settings SPA calls the
existing `listTypeAttributes(typeId)` (`@/cmdb/api/citype`,
`GET /api/v1/cmdb/ci-types/{ref}/attributes`). `LinkDialog` loads it whenever
the CI type changes; failure leaves an empty suggestion list.

## Frontend (`web`)

- Settings → CI monitoring link table: one row per link (key `link.id`),
  sorted by CI type then priority; shows a condition summary (e.g.
  `os = linux` or "默认") and priority; edit/delete call the id-based APIs.
- `LinkDialog` additions:
  - Priority number input (default 100).
  - Condition editor: rows of attribute `Autocomplete` (type attribute
    suggestions, free text allowed) + operator `Select` (`eq`/`ne`/`regex`) +
    value `Input`; hint that all conditions must match and an empty list is the
    default fallback.
  - Grafana 变量映射 rows: source mode (`CI 属性` / `固定值`), source
    `Autocomplete` over CI attributes or plain `Input` for a fixed value,
    target `Autocomplete` over dashboard variable names (loaded from the
    options endpoint when connection/dashboard UID change; free text allowed).
  - Prometheus 标签映射 rows: source `Autocomplete` over CI attributes;
    target `Autocomplete` over Prometheus label names (loaded when the
    connection changes; free text allowed).
  - Preview continues to test the draft link against a CI ID and displays
    `condition_matched` / vars / labels / matched alerts.
- Monitoring tab (`CIMonitoringTab`): add a hint for `reason ===
  "no_matching_link"`.
- Reuse existing `Autocomplete`, `Select`, `Input`, `Modal` components and
  `.og-*` styles per the frontend design language doc; run the required
  light/dark screenshots at 390/768/1280/1920 px.

## Compatibility and Rollout

- Additive schema change; old rows become unconditional default links.
- Old link endpoints keep working for existing clients/tests.
- Rolling deployment caveat: once multiple links exist for one type, an
  instance still running the old binary would read only one arbitrary row and
  its startup `AutoMigrate` would try to recreate the unique index. Upgrade
  all manager instances before configuring multiple links for a type; no
  multi-link data exists at upgrade time.
- No new external dependencies, no credential storage changes.

## Non-goals

- Conditions based on anything other than CI instance attributes (no alerts,
  time, or user context).
- Fixed values for Prometheus label mapping (already expressible as extra
  matchers).
- Grafana raw URL parameters outside `var-<name>` (e.g. `kiosk`); fixed
  variables are dashboard variables.
- Per-user dashboard overrides, reverse proxy, or Grafana login management.
- Editing a link's provider or CI type after creation.

## Testing

- Go biz: condition evaluation (`eq`/`ne`/`regex`, missing attribute),
  ordering (priority, unconditional last), default-only and no-match reasons,
  fixed variable resolution, validation (duplicate default, invalid regex,
  both/neither source fields), preview with unmatched conditions.
- Go store: migration drops the unique index and allows two links for one
  type; CRUD by id; list by type; existing default upsert path.
- Go HTTP: new create/update/delete routes, legacy routes unchanged, options
  endpoints (stub dashboard/labels readers), admin gating.
- `pkg/promquery`: `Labels` parsing and error mapping.
- Frontend: settings tests updated for id-based links, condition rows, fixed
  value mode, preview condition result, options mocks; monitoring tab
  no-match hint.
- Verification: `go test -race` on affected packages, `make arch-lint`,
  `npm test`, `npm run build`, `npm run lint`, browser screenshots.
