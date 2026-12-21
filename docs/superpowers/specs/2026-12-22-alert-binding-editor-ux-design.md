# Alert Binding Editor UX Redesign

## Goal

Make Alertmanager → Yida form field mapping easy to read and configure:
every row shows a selectable source field, a selectable target Yida field,
and the resolved sample/output value; advanced options stay out of the way.
Keep the existing Hilbert binding definition and Morse execution protocol
unchanged.

## Approaches Considered

1. **Editor IA rework with compatible definition (chosen).** Rework the
   editor around an explicit source-kind → source-field → target-field row
   model and a sample-payload source tree, while serializing to the existing
   `AlertBindingDefinition` shape. Small blast radius, no Morse changes.
2. **Backend mapping protocol redesign.** Introduce generic
   `source/transform/target` objects. Useful for future CMDB/connector work,
   but requires Hilbert + Morse sync/runtime migration and is unnecessary for
   this UX problem.
3. **Incremental tweaks.** Improve selects and labels only; does not solve
   discoverability, unmapped target fields, or per-row output preview.

## Design

- Editor uses a wide modal (`2xl`, resizable) with a responsive two-column
  workspace on larger screens; works stacked on narrow screens.
- Left side: sample Alertmanager payload textarea plus a searchable alert
  field tree. Standard/common fields are always available; sample payload
  fields add sample values. Clicking a field adds a mapping row.
- Right side: target form section (app, form UUID with auto-load on blur and
  refresh, loaded field count) and mapping rows.
- Each mapping row exposes:
  - source kind: alert field, constant, template expression, now,
    offset-from-now, rich-text template (filtered by target field type);
  - source field picker for alert paths (with manual fallback);
  - target Yida field picker loaded from form metadata (with manual fallback);
  - sample value / preview value / inline validation and preview errors;
  - advanced settings collapsed by default: labels, type, default, required,
    rich-text fallback template, UUID path list.
- Unmapped Yida fields are listed with one-click add; mapping header shows
  mapped/total counts.
- Event field selection uses multi-select checkboxes over mapped target
  fields instead of comma-separated text.
- Display column settings remain available in an advanced section.
- Preview stays backed by the existing Hilbert/Morse preview endpoint, with
  results echoed back onto each mapping row; raw JSON remains available.

## Data Model Compatibility

The UI derives a `sourceKind` view model from existing field keys and
serializes back to the exact existing keys (`path`, `value`, `value_template`,
`action`, `template`, `default`, `required`, labels, type). Definitions
round-trip without mutation, including `action: now`, `offset_now`, rich-text
path+template fallback, UUID path lists, event field lists, and display
column positions.

## Non-goals

- No changes to Hilbert/K8s/Morse wire protocol or runtime delivery.
- No form discovery/list endpoint; target form UUID remains entered or loaded
  from an existing binding.
