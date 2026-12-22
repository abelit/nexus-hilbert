# Alert Binding Test Send Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a page-level test-send action to the alert form binding editor that sends the current sample payload through the published binding to Morse and creates a real `[测试]` Yida instance.

**Architecture:** Hilbert adds an admin-only `POST /v1/alert-bindings/{key}/test-send` endpoint. The biz usecase validates the binding is published, rewrites the Alertmanager payload into a marked test alert (new fingerprint, current startsAt, firing status, `[测试] ` title prefix), forwards it through the existing Morse connection to `POST /api/v1/webhook/dingtalk/yidaflow/instances/{key}`, and parses Morse delivery results. The editor's preview area adds a test-send button with confirmation and result display; it uses published bindings only.

**Tech Stack:** Go 1.25, chi, GORM/SQLite tests, React 18/TypeScript, Vitest/MSW, Tailwind.

**Spec:** `docs/superpowers/specs/2026-12-22-alert-binding-test-send-design.md`

## Global Constraints

- Existing preview behavior must remain unchanged.
- User-facing strings use `tr('中文', 'English')`; code comments in English.
- Test send only works for bindings with `active_version > 0`; unpublished bindings return a clear conflict error.
- Test payloads get a new 16-char hex fingerprint, current UTC `startsAt`, `status=firing`, sentinel `endsAt`, and `[测试] ` title prefix (no duplicate prefix).
- Confirmation is required before any real Yida write.

## Review Focus

- Payloads with zero alerts, non-object JSON, or malformed alerts: rejected before calling Morse.
- Bindings matching rules may exclude the sample alert: Morse returns no results and UI explains no delivery occurred instead of claiming success.
- Morse returns skipped/failed result rows: UI surfaces `status/reason/notify_status` rather than treating HTTP 200 as delivery success.
- Draft edits after publish: test send uses the published version and the UI says so.
- Duplicate clicks: button disabled while sending.

### Task 1: Backend test-send usecase and forwarder

**Files:**
- Create: `internal/manager/biz/alertbinding/test_send.go`
- Modify: `internal/manager/biz/alertbinding/usecase.go` (`MorseForwarder` interface)
- Modify: `internal/manager/biz/alertbinding/hilbert_forwarder.go`
- Test: `internal/manager/biz/alertbinding/test_send_test.go`
- Test: `internal/manager/biz/alertbinding/forwarder_test.go`

**Interfaces:**
- Produces: `Usecase.TestSend(ctx context.Context, key string, payload json.RawMessage) (*TestSendOutput, error)`
- Produces: `TestSendOutput{BindingKey string; BindingVersion int; Results []TestSendResult}`
- Produces: `TestSendResult` fields `alert_id`, `form_instance_id`, `notify_status`, `binding_key`, `binding_version`, `status`, `reason`.
- Extends `MorseForwarder` with `TestSend(ctx context.Context, key string, payload json.RawMessage) (json.RawMessage, error)`.

- [ ] Add tests for transformation/forwarding, unpublished/not-found/invalid payloads, skipped/failed results, and Morse errors.
- [ ] Implement `test_send.go`, forwarder method, and interface extension; run `go test -race ./internal/manager/biz/alertbinding/...`.

### Task 2: Backend HTTP route and audit

**Files:**
- Modify: `internal/manager/server/alertbinding/http.go`
- Modify: `internal/pkg/auditctx/event.go`
- Modify: `internal/manager/model/audit/log.go`
- Test: `internal/manager/server/alertbinding/test_send_http_test.go`
- Test: `internal/manager/server/alertbinding/http_test.go`

**Interfaces:**
- Produces: `POST /v1/alert-bindings/{key}/test-send` admin route, request `{"payload": ...}`, response `TestSendOutput`, audit action `alert_binding_test_send`.

- [ ] Add route tests (admin success, non-admin forbidden, unpublished conflict, upstream error mapping) and route registration assertion.
- [ ] Implement handler, route, and audit action; run `go test -race ./internal/manager/server/alertbinding/...`.

### Task 3: Frontend API and editor test-send UI

**Files:**
- Modify: `web/src/api/alertBindings.ts`
- Modify: `web/src/pages/federation/settings/AlertBindingPreview.tsx`
- Modify: `web/src/pages/federation/settings/AlertBindingEditor.tsx`
- Test: `web/src/pages/federation/settings/AlertBindingsCard.test.tsx`

**Interfaces:**
- Produces: `testSendAlertBinding(key, payload)` -> `AlertBindingTestSendResult`.
- `AlertBindingPreview` accepts optional `testSend` prop with `disabledReason`, `publishedVersion`, and `onSend(payload)`.
- Editor disables test send for new/unpublished bindings and passes current sample payload; confirmation explains real Yida creation and test markings.

- [ ] Add tests for disabled state, confirmation cancel/confirm, request body, result instance ID/status, empty results, and error.
- [ ] Implement API + UI; run targeted Vitest and ESLint.

### Task 4: Docs and verification

**Files:**
- Modify: `docs/install/federation-sources.md`

- [ ] Document page test-send behavior, test markings, and published-version/post-only semantics.
- [ ] Run Go race tests for affected packages, targeted web tests, web build and lint.
- [ ] Check UI in real browser light/dark if available; otherwise report limitation honestly.
