# Alert Binding Editor UX Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rework the alert form binding editor into a clear source → target mapping workspace with selectable alert sources and Yida fields, sample values, per-row preview, and collapsed advanced settings, with no wire protocol changes.

**Architecture:** Pure helpers in `alertPaths.ts` and a new `alertMappingModel.ts` handle sample field extraction, source-kind derivation/round-trip serialization, and preview parsing. New presentational components `AlertSourcePanel.tsx` and `AlertMappingRow.tsx` render the two-column editor used by `AlertBindingEditor.tsx`. `AlertBindingPreview.tsx` gains a controlled-input hiding option and result callback for row-level feedback.

**Tech Stack:** React 18, TypeScript, Tailwind, Base UI Select/Checkbox wrappers, Vitest + Testing Library + MSW.

**Spec:** `docs/superpowers/specs/2026-12-22-alert-binding-editor-ux-design.md`

## Global Constraints

- Existing `AlertBindingDefinition` JSON shape must remain unchanged; existing bindings must round-trip exactly.
- Keep existing accessible labels/button names relied on by tests (`Alertmanager 载荷 JSON`, `保存草稿`, `发布`, `已加载 N 个表单字段`, datalists `#ab-alert-paths`, `#ab-yida-form-fields`).
- User-facing strings must use `useI18n().tr(zh, en)`; code comments in English.
- Do not use `role="alert"` for inline row warnings; reserve it for server/preview errors.
- No commits in this session unless the user asks.

---

### Task 1: Extend alert source field helpers

**Files:**
- Modify: `web/src/pages/federation/settings/alertPaths.ts`
- Test: `web/src/pages/federation/settings/alertPaths.test.ts`

**Interfaces:**
- Produces:
  - `type AlertFieldGroup = 'labels' | 'annotations' | 'system' | 'other'`
  - `type AlertFieldOption = { path: string; group: AlertFieldGroup; hasSample: boolean; sampleValue?: unknown }`
  - `SAMPLE_ALERT_PAYLOAD: string`
  - `parseAlertSample(payloadText: string): { payload: Record<string, unknown>; alerts: Record<string, unknown>[] } | null`
  - `resolveSamplePath(payloadText: string, path: string): { validPayload: boolean; found: boolean; value?: unknown }`
  - `buildAlertFieldOptions(payloadText: string): AlertFieldOption[]`
  - `formatSampleValue(value: unknown, maxLength?: number): string`

- [ ] Add tests for standard fields without sample, sample value extraction/grouping, `.` whole-alert resolution, and invalid JSON.
- [ ] Implement helpers while leaving `extractAlertPaths` behavior and existing tests unchanged.
- [ ] Run `npx vitest run src/pages/federation/settings/alertPaths.test.ts`.

### Task 2: Add UI mapping model and serialization

**Files:**
- Create: `web/src/pages/federation/settings/alertMappingModel.ts`
- Test: `web/src/pages/federation/settings/alertMappingModel.test.ts`

**Interfaces:**
- Produces:
  - `type FieldSourceKind = 'alert_path' | 'constant' | 'template' | 'now' | 'offset_now' | 'rich_text_template'`
  - `type FieldRow = { ...existing FieldRow columns; sourceKind; advancedOpen; pathManual; targetManual }`
  - `emptyFieldRow`, `fieldRowFrom`, `isBlankField`, `jsonToFieldText`, `parseFieldText`, `splitList`
  - `sourceKindOptionsForType(type: string, current: FieldSourceKind): FieldSourceKind[]`
  - `applySourceKind(field: FieldRow, kind: FieldSourceKind): FieldRow`
  - `applyFieldType(field: FieldRow, type: string): FieldRow`
  - `buildBindingField(field: FieldRow): AlertBindingField`
  - `parsePreviewFormData(raw: unknown): Record<string, unknown> | null`
  - `previewErrorsForField(errors: unknown, fieldID: string, definitionIndex: number | null): string[]`

- [ ] Write tests covering source-kind derivation for path/value/value_template/action/template and round-trip field serialization.
- [ ] Implement the model; ensure `action: now`, `offset_now`, uuid path lists, rich-text template, JSON constants, and default/required round-trip.
- [ ] Run `npx vitest run src/pages/federation/settings/alertMappingModel.test.ts`.

### Task 3: Add source panel and mapping row components

**Files:**
- Create: `web/src/pages/federation/settings/AlertSourcePanel.tsx`
- Create: `web/src/pages/federation/settings/AlertMappingRow.tsx`

**Interfaces:**
- `AlertSourcePanel` props: `payloadText`, `onPayloadChange`, `fieldOptions`, `usedPaths`, `onPickField(path)`.
- `AlertMappingRow` props: `index`, `field`, `formFields`, `alertFieldOptions`, `samplePayloadText`, `previewItem`, `definitionIndex`, `duplicateTarget`, `typeOptions`, `templateOptions`, callbacks `onChange`, `onSourceKindChange`, `onTypeChange`, `onPickYidaField`, `onMove`, `onRemove`, `isFirst`, `isLast`.

- [ ] Implement left source panel: payload textarea (label `Alertmanager 载荷 JSON`), example button, search, grouped selectable field buttons with sample values and used indicator.
- [ ] Implement mapping row: source kind select, alert field picker/manual fallback, constant/template/now/offset/rich-text source controls, target field picker/manual fallback, sample preview, target metadata, inline duplicate/validation/preview output, per-row advanced settings collapsed by default, move/remove actions.
- [ ] Run typecheck (`npm run typecheck`) and existing relevant tests.

### Task 4: Wire editor and preview, update Modal sizing

**Files:**
- Modify: `web/src/components/Modal.tsx` (`2xl` size support)
- Modify: `web/src/pages/federation/settings/AlertBindingPreview.tsx` (`hidePayloadInput`, `onResultChange`)
- Modify: `web/src/pages/federation/settings/AlertBindingEditor.tsx`

**Interfaces:**
- `AlertBindingPreview` adds optional `hidePayloadInput?: boolean` and `onResultChange?(result: AlertBindingPreviewResult | null): void`.
- Editor builds `alertFieldOptions` from sample text, passes active form fields only when loaded for current UUID, uses model serialization, exposes mapping row preview results, event field checkbox selection, and unmapped-field quick add.

- [ ] Preserve the existing load/round-trip behavior and exact definition serialization.
- [ ] Use wide/resizable modal, two-column workspace with responsive stacking, left source panel, right target + rows, preview at bottom with hidden duplicate payload input.
- [ ] Add unmapped Yida field list with click-to-add and mapped/total counter; auto-load fields on UUID blur; refresh button.
- [ ] Run `npm run typecheck` and `npx vitest run src/pages/federation/settings/AlertBindingsCard.test.tsx src/pages/federation/settings/alertPaths.test.ts src/pages/federation/settings/alertMappingModel.test.ts`.

### Task 5: Integration tests and polish

**Files:**
- Modify: `web/src/pages/federation/settings/AlertBindingsCard.test.tsx`

- [ ] Add tests for: standard fields without sample, clicking a source field creates a row, sample values show in source tree, selecting a target field from metadata updates type/label, unmapped fields quick add, advanced settings collapsed/expanded, per-row preview output/errors, event field checkboxes, target field auto-load on blur.
- [ ] Run relevant tests and typecheck until green; fix any regressions.
