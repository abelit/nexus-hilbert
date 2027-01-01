package alertbinding

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal test definition: %v", err)
	}
	return b
}

func minimalDefinition(fields ...any) map[string]any {
	if len(fields) == 0 {
		fields = []any{map[string]any{
			"field": "f1",
			"type":  "text",
			"path":  "annotations.title",
		}}
	}
	return map[string]any{
		"match":  map[string]any{},
		"target": map[string]any{"app": "cgzair_prod", "form_uuid": "FORM-XXXX"},
		"fields": fields,
		"events": map[string]any{},
	}
}

func definitionWithField(field map[string]any) map[string]any {
	return minimalDefinition(field)
}

func definitionWithLabels(conditions ...any) map[string]any {
	def := minimalDefinition()
	def["match"] = map[string]any{"labels": conditions}
	return def
}

func definitionWithDisplay(display map[string]any) map[string]any {
	def := minimalDefinition()
	def["display"] = display
	return def
}

func validFullDefinition() map[string]any {
	return map[string]any{
		"match": map[string]any{
			"receiver": "yida-cgzair",
			"labels": []any{
				map[string]any{"path": "labels.environment", "op": "eq", "value": "prod"},
				map[string]any{"path": "labels.severity", "op": "in", "values": []any{"critical", "important"}},
				map[string]any{"path": "labels.team", "op": "not_in", "values": []any{"noise"}},
				map[string]any{"path": "labels.service", "op": "regex", "value": "^pay-.*$"},
				map[string]any{"path": "labels.owner", "op": "ne", "value": "nobody"},
				map[string]any{"path": "labels.region", "op": "exists", "value": true},
			},
		},
		"target": map[string]any{
			"app":              "cgzair_prod",
			"form_uuid":        "FORM-XXXX",
			"message_template": "alert_detail_dark_v2.html.j2",
		},
		"fields": []any{
			map[string]any{"field": "textField_title", "label": "告警标题", "label_en": "Alert title", "type": "text", "path": "annotations.title", "default": "No Summary Provided"},
			map[string]any{"field": "editorField_detail", "label": "告警详情", "type": "rich_text", "path": "annotations.details", "template": "alert_detail_dark_v2.html.j2"},
			map[string]any{"field": "textField_kv", "label": "告警加工信息", "type": "text", "value_template": "{{ alert | labels_annotations_kv }}"},
			map[string]any{"field": "jsonField_raw", "type": "json", "path": "."},
			map[string]any{"field": "uuidField_id", "type": "uuid", "path": []any{"fingerprint", "startsAt"}},
			map[string]any{"field": "dateField_start", "type": "timestamp", "path": "startsAt"},
			map[string]any{"field": "dateField_sla", "type": "timestamp", "action": "offset_now", "path": "labels.cmdb_service_sla_response_time"},
			map[string]any{"field": "dateField_now", "type": "timestamp", "action": "now"},
			map[string]any{"field": "numField_x", "type": "number", "value": 42},
			map[string]any{"field": "empField_owner", "type": "employee", "path": "labels.owner", "default": ""},
			map[string]any{"field": "selectField_multi", "type": "multi_select", "path": "labels.regions"},
			map[string]any{"field": "tableField_tbl", "type": "table", "path": "annotations.table", "required": true},
		},
		"events": map[string]any{
			"fired":    map[string]any{"action": "start_instance"},
			"resolved": map[string]any{"action": "update_instance", "fields": []any{"selectField_x", "dateField_y"}},
		},
		"display": map[string]any{
			"federation_kind": "external_alert",
			"path_prefix":     "",
			"columns": []any{
				map[string]any{"column_key": "alert_title", "field": "textField_title", "label_zh": "告警标题", "label_en": "Alert title", "render": "text", "position": 10},
				map[string]any{"column_key": "alert_sla_time", "field": "dateField_sla", "render": "time"},
			},
		},
	}
}

func checkValidRaw(t *testing.T, raw []byte, full bool) {
	t.Helper()
	if got := ValidateDefinition(raw, full); got != nil {
		t.Fatalf("ValidateDefinition(full=%v) unexpected errors: %v", full, got)
	}
}

func checkValidDefinition(t *testing.T, def map[string]any, full bool) {
	t.Helper()
	checkValidRaw(t, mustJSON(t, def), full)
}

func checkInvalidRaw(t *testing.T, raw []byte, full bool, fieldSubstr, reasonSubstr string) {
	t.Helper()
	got := ValidateDefinition(raw, full)
	if got == nil || len(got.Errors) == 0 {
		t.Fatalf("ValidateDefinition(full=%v) expected error containing field %q reason %q, got nil", full, fieldSubstr, reasonSubstr)
	}
	for _, e := range got.Errors {
		if strings.Contains(e.Field, fieldSubstr) && strings.Contains(e.Reason, reasonSubstr) {
			return
		}
	}
	t.Fatalf("ValidateDefinition(full=%v) expected error containing field %q reason %q, got %#v", full, fieldSubstr, reasonSubstr, got.Errors)
}

func checkInvalidDefinition(t *testing.T, def map[string]any, full bool, fieldSubstr, reasonSubstr string) {
	t.Helper()
	checkInvalidRaw(t, mustJSON(t, def), full, fieldSubstr, reasonSubstr)
}

func TestValidateDefinitionValid(t *testing.T) {
	def := validFullDefinition()
	checkValidDefinition(t, def, true)
	checkValidDefinition(t, def, false)

	// A minimal definition with an empty match and no display is valid too.
	checkValidDefinition(t, minimalDefinition(), true)
	checkValidDefinition(t, minimalDefinition(), false)
}

func TestParseDefinitionValid(t *testing.T) {
	raw := mustJSON(t, validFullDefinition())
	def, err := ParseDefinition(raw)
	if err != nil {
		t.Fatalf("ParseDefinition: %v", err)
	}
	if def.Target.App != "cgzair_prod" || def.Target.FormUUID != "FORM-XXXX" {
		t.Fatalf("unexpected target: %+v", def.Target)
	}
	if def.Target.MessageTemplate != "alert_detail_dark_v2.html.j2" {
		t.Fatalf("unexpected message_template: %q", def.Target.MessageTemplate)
	}
	if def.Match.Receiver != "yida-cgzair" || len(def.Match.Labels) != 6 {
		t.Fatalf("unexpected match: %+v", def.Match)
	}
	if len(def.Fields) != 12 {
		t.Fatalf("expected 12 fields, got %d", len(def.Fields))
	}
	if def.Fields[0].Field != "textField_title" || def.Fields[0].Type != "text" {
		t.Fatalf("unexpected first field: %+v", def.Fields[0])
	}
	if def.Fields[6].Action != "offset_now" {
		t.Fatalf("unexpected timestamp action: %+v", def.Fields[6])
	}
	if def.Events.Fired.Action != "start_instance" || def.Events.Resolved.Action != "update_instance" {
		t.Fatalf("unexpected events: %+v", def.Events)
	}
	if len(def.Events.Resolved.Fields) != 2 {
		t.Fatalf("unexpected resolved fields: %+v", def.Events.Resolved.Fields)
	}
	if def.Display == nil || len(def.Display.Columns) != 2 || def.Display.Columns[0].ColumnKey != "alert_title" {
		t.Fatalf("unexpected display: %+v", def.Display)
	}
}

func TestParseDefinitionErrors(t *testing.T) {
	if _, err := ParseDefinition([]byte(`null`)); err == nil || !strings.Contains(err.Error(), "JSON object") {
		t.Fatalf("expected JSON object error for null, got %v", err)
	}
	if _, err := ParseDefinition([]byte(`[]`)); err == nil || !strings.Contains(err.Error(), "JSON object") {
		t.Fatalf("expected JSON object error for array, got %v", err)
	}
	if _, err := ParseDefinition([]byte(`   `)); err == nil {
		t.Fatalf("expected error for empty input")
	}
	if _, err := ParseDefinition([]byte(`{"match":{},"target":{"app":"a","form_uuid":"f"},"fields":[{"field":"f","type":"text"}],"events":{}} trailing`)); err == nil {
		t.Fatalf("expected trailing data error")
	}
	if _, err := ParseDefinition([]byte(`{"match":{}} {"match":{}}`)); err == nil || !strings.Contains(err.Error(), "trailing") {
		t.Fatalf("expected trailing JSON value error, got %v", err)
	}
	if _, err := ParseDefinition([]byte(`{"bogus":true}`)); err == nil || !strings.Contains(err.Error(), `unknown field "bogus"`) {
		t.Fatalf("expected unknown field error, got %v", err)
	}
}

func TestValidateDefinitionDecodeErrors(t *testing.T) {
	for _, full := range []bool{false, true} {
		checkInvalidRaw(t, []byte(`{`), full, "", "unexpected EOF")
		checkInvalidRaw(t, []byte(`null`), full, "", "JSON object")
		checkInvalidRaw(t, []byte(`{"bogus":true}`), full, "bogus", "unknown field")
		checkInvalidRaw(t, []byte(`{"fields":"nope"}`), full, "fields", "cannot unmarshal")
		// encoding/json reports the nested field as "fields.required" on Go 1.26
		// and "fields.0.required" on Go 1.27; assert the leaf the operator sees.
		checkInvalidRaw(t, []byte(`{"fields":[{"field":"f","type":"text","required":"yes"}]}`), full, "required", "cannot unmarshal")
	}
}

func TestValidateDefinitionDraftAcceptsPartial(t *testing.T) {
	partials := []struct {
		name string
		raw  string
	}{
		{"empty object", `{}`},
		{"missing target", `{"match":{},"fields":[{"field":"f1","type":"text","path":"x"}],"events":{}}`},
		{"empty target", `{"match":{},"target":{"app":"","form_uuid":""},"fields":[{"field":"f1","type":"text"}],"events":{}}`},
		{"empty fields", `{"match":{},"target":{"app":"a","form_uuid":"f"},"fields":[],"events":{}}`},
		{"incomplete field item", `{"fields":[{}]}`},
		{"unknown field type", `{"fields":[{"field":"f1","type":"bogus"}]}`},
		{"missing field id", `{"fields":[{"type":"text","path":"x"}]}`},
		{"conflicting value and path", `{"fields":[{"field":"f1","type":"text","value":"x","path":"y"}]}`},
		{"path and value_template", `{"fields":[{"field":"f1","type":"text","path":"y","value_template":"{{ x }}"}]}`},
		{"bad timestamp action", `{"fields":[{"field":"f1","type":"text","action":"now"},{"field":"f2","type":"timestamp","action":"append"}]}`},
		{"rich_text incomplete", `{"fields":[{"field":"f1","type":"rich_text"}]}`},
		{"template on non-rich_text", `{"fields":[{"field":"f1","type":"text","template":"x.j2"}]}`},
		{"path list on non-uuid", `{"fields":[{"field":"f1","type":"text","path":["a","b"]}]}`},
		{"event action", `{"events":{"fired":{"action":"create_instance"}}}`},
		{"display enums", `{"display":{"federation_kind":"alert","columns":[{"column_key":"Bad Key","render":"number"}]}}`},
		{"bad column_key and duplicate", `{"display":{"columns":[{"column_key":"Bad Key"},{"column_key":"Bad Key"}]}}`},
		{"invalid regex", `{"match":{"labels":[{"path":"labels.a","op":"regex","value":"["}]}}`},
	}
	for _, tc := range partials {
		t.Run(tc.name, func(t *testing.T) {
			checkValidRaw(t, []byte(tc.raw), false)
		})
	}
}

func TestValidateDefinitionUnknownKeys(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(map[string]any)
		key    string
	}{
		{"top-level", func(d map[string]any) { d["extra"] = true }, "extra"},
		{"match", func(d map[string]any) { d["match"].(map[string]any)["extra"] = true }, "extra"},
		{"label condition", func(d map[string]any) {
			d["match"] = map[string]any{"labels": []any{map[string]any{
				"path": "labels.a", "op": "eq", "value": "x", "extra": true,
			}}}
		}, "extra"},
		{"target", func(d map[string]any) { d["target"].(map[string]any)["extra"] = true }, "extra"},
		{"field", func(d map[string]any) {
			d["fields"] = []any{map[string]any{
				"field": "f1", "type": "text", "path": "x", "extra": true,
			}}
		}, "extra"},
		{"events", func(d map[string]any) { d["events"].(map[string]any)["extra"] = true }, "extra"},
		{"event spec", func(d map[string]any) {
			d["events"] = map[string]any{"fired": map[string]any{"action": "start_instance", "extra": true}}
		}, "extra"},
		{"display", func(d map[string]any) {
			d["display"] = map[string]any{"federation_kind": "external_alert", "extra": true}
		}, "extra"},
		{"display column", func(d map[string]any) {
			d["display"] = map[string]any{"columns": []any{map[string]any{"column_key": "alert_title", "extra": true}}}
		}, "extra"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			def := minimalDefinition()
			tc.mutate(def)
			checkInvalidDefinition(t, def, false, tc.key, "unknown field")
			checkInvalidDefinition(t, def, true, tc.key, "unknown field")
		})
	}
}

func TestValidateMatchOperatorsValid(t *testing.T) {
	conditions := []map[string]any{
		{"path": "labels.environment", "op": "eq", "value": "prod"},
		{"path": "labels.environment", "op": "ne", "value": "prod"},
		{"path": "labels.environment", "op": "eq", "value": ""},
		{"path": "labels.severity", "op": "in", "values": []any{"critical", "important"}},
		{"path": "labels.severity", "op": "not_in", "values": []any{"info"}},
		{"path": "labels.service", "op": "regex", "value": "^pay-[0-9]+$"},
		{"path": "labels.owner", "op": "exists", "value": true},
		{"path": "labels.owner", "op": "exists", "value": false},
	}
	for _, cond := range conditions {
		t.Run(fmt.Sprintf("%v_%v", cond["op"], cond["value"]), func(t *testing.T) {
			checkValidDefinition(t, definitionWithLabels(cond), true)
			checkValidDefinition(t, definitionWithLabels(cond), false)
		})
	}
}

func TestValidateMatchOperatorsInvalid(t *testing.T) {
	tests := []struct {
		name       string
		cond       map[string]any
		field      string
		reason     string
		draftValid bool
	}{
		{
			name:   "ne without value",
			cond:   map[string]any{"path": "labels.a", "op": "ne"},
			field:  "match.labels[0].value",
			reason: "value is required",
		},
		{
			name:   "eq with values",
			cond:   map[string]any{"path": "labels.a", "op": "eq", "values": []any{"x"}},
			field:  "match.labels[0].values",
			reason: "values must not be set",
		},
		{
			name:   "eq with value not string",
			cond:   map[string]any{"path": "labels.a", "op": "eq", "value": 123},
			field:  "match.labels[0].value",
			reason: "value must be a string",
		},
		{
			name:   "ne with bool value",
			cond:   map[string]any{"path": "labels.a", "op": "ne", "value": true},
			field:  "match.labels[0].value",
			reason: "value must be a string",
		},
		{
			name:   "in without values",
			cond:   map[string]any{"path": "labels.a", "op": "in"},
			field:  "match.labels[0].values",
			reason: "at least one item",
		},
		{
			name:   "in with empty values",
			cond:   map[string]any{"path": "labels.a", "op": "in", "values": []any{}},
			field:  "match.labels[0].values",
			reason: "at least one item",
		},
		{
			name:   "in with value",
			cond:   map[string]any{"path": "labels.a", "op": "in", "values": []any{"x"}, "value": "x"},
			field:  "match.labels[0].value",
			reason: "value must not be set",
		},
		{
			name:   "not_in without values",
			cond:   map[string]any{"path": "labels.a", "op": "not_in"},
			field:  "match.labels[0].values",
			reason: "at least one item",
		},
		{
			name:   "not_in with empty values",
			cond:   map[string]any{"path": "labels.a", "op": "not_in", "values": []any{}},
			field:  "match.labels[0].values",
			reason: "at least one item",
		},
		{
			name:   "exists without value",
			cond:   map[string]any{"path": "labels.a", "op": "exists"},
			field:  "match.labels[0].value",
			reason: "value is required",
		},
		{
			name:   "exists with string value",
			cond:   map[string]any{"path": "labels.a", "op": "exists", "value": "true"},
			field:  "match.labels[0].value",
			reason: "value must be a boolean",
		},
		{
			name:   "exists with number value",
			cond:   map[string]any{"path": "labels.a", "op": "exists", "value": 1},
			field:  "match.labels[0].value",
			reason: "value must be a boolean",
		},
		{
			name:   "exists with values",
			cond:   map[string]any{"path": "labels.a", "op": "exists", "value": true, "values": []any{"x"}},
			field:  "match.labels[0].values",
			reason: "values must not be set",
		},
		{
			name:   "regex without value",
			cond:   map[string]any{"path": "labels.a", "op": "regex"},
			field:  "match.labels[0].value",
			reason: "value is required",
		},
		{
			name:       "regex invalid pattern",
			cond:       map[string]any{"path": "labels.a", "op": "regex", "value": "["},
			field:      "match.labels[0].value",
			reason:     "invalid regex",
			draftValid: true,
		},
		{
			name:   "regex with values",
			cond:   map[string]any{"path": "labels.a", "op": "regex", "value": "x", "values": []any{"x"}},
			field:  "match.labels[0].values",
			reason: "values must not be set",
		},
		{
			name:   "unknown op",
			cond:   map[string]any{"path": "labels.a", "op": "contains", "value": "x"},
			field:  "match.labels[0].op",
			reason: "unknown op",
		},
		{
			name:   "missing op",
			cond:   map[string]any{"path": "labels.a", "value": "x"},
			field:  "match.labels[0].op",
			reason: "op is required",
		},
		{
			name:   "missing path",
			cond:   map[string]any{"op": "eq", "value": "x"},
			field:  "match.labels[0].path",
			reason: "path is required",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			def := definitionWithLabels(tc.cond)
			checkInvalidDefinition(t, def, true, tc.field, tc.reason)
			if tc.draftValid {
				checkValidDefinition(t, def, false)
			} else {
				checkInvalidDefinition(t, def, false, tc.field, tc.reason)
			}
		})
	}
}

func TestValidateRichTextRequirements(t *testing.T) {
	missing := definitionWithField(map[string]any{"field": "editorField_x", "type": "rich_text"})

	// Draft mode allows an incomplete rich_text field.
	checkValidDefinition(t, missing, false)
	checkInvalidDefinition(t, missing, true, "fields[0]", "rich_text field requires")

	// Any of path, template, or target.message_template satisfies full validation.
	withPath := definitionWithField(map[string]any{"field": "editorField_x", "type": "rich_text", "path": "annotations.details"})
	checkValidDefinition(t, withPath, true)

	withTemplate := definitionWithField(map[string]any{"field": "editorField_x", "type": "rich_text", "template": "alert_detail_dark_v2.html.j2"})
	checkValidDefinition(t, withTemplate, true)

	withTargetTemplate := definitionWithField(map[string]any{"field": "editorField_x", "type": "rich_text"})
	withTargetTemplate["target"].(map[string]any)["message_template"] = "alert_detail_dark_v2.html.j2"
	checkValidDefinition(t, withTargetTemplate, true)

	// Blank template does not satisfy the fallback.
	withBlankTemplate := definitionWithField(map[string]any{"field": "editorField_x", "type": "rich_text", "template": "   "})
	checkInvalidDefinition(t, withBlankTemplate, true, "fields[0]", "rich_text field requires")

	// value_template is not a rich_text template fallback.
	withValueTemplate := definitionWithField(map[string]any{"field": "editorField_x", "type": "rich_text", "value_template": "{{ x }}"})
	checkInvalidDefinition(t, withValueTemplate, true, "fields[0]", "rich_text field requires")
}

func TestValidateFieldTypes(t *testing.T) {
	types := []string{"text", "number", "employee", "multi_select", "table", "timestamp", "json", "rich_text", "uuid"}
	for _, typ := range types {
		t.Run(typ, func(t *testing.T) {
			field := map[string]any{"field": "f1", "type": typ, "path": "annotations.title"}
			checkValidDefinition(t, definitionWithField(field), true)
		})
	}

	checkInvalidDefinition(t, definitionWithField(map[string]any{"field": "f1", "type": "date", "path": "x"}), true, "fields[0].type", "unknown type")
	checkInvalidDefinition(t, definitionWithField(map[string]any{"field": "f1", "type": "bogus"}), true, "fields[0].type", "unknown type")
	checkValidDefinition(t, definitionWithField(map[string]any{"field": "f1", "type": "bogus"}), false)
	checkInvalidDefinition(t, definitionWithField(map[string]any{"field": "f1"}), true, "fields[0].type", "type is required")
}

func TestValidateFieldIdentificationAndNonEmptyFields(t *testing.T) {
	emptyFields := minimalDefinition()
	emptyFields["fields"] = []any{}
	checkInvalidDefinition(t, emptyFields, true, "fields", "must not be empty")
	checkValidDefinition(t, emptyFields, false)

	missingID := definitionWithField(map[string]any{"type": "text", "path": "x"})
	checkInvalidDefinition(t, missingID, true, "fields[0].field", "field is required")
	checkValidDefinition(t, missingID, false)

	blankID := definitionWithField(map[string]any{"field": "  ", "type": "text", "path": "x"})
	checkInvalidDefinition(t, blankID, true, "fields[0].field", "field is required")
	checkValidDefinition(t, blankID, false)
}

func TestValidateFieldActions(t *testing.T) {
	valid := []map[string]any{
		{"field": "f1", "type": "timestamp", "path": "startsAt"},
		{"field": "f1", "type": "timestamp", "action": "now"},
		{"field": "f1", "type": "timestamp", "action": "offset_now", "path": "labels.cmdb_service_sla_response_time"},
	}
	for i, field := range valid {
		t.Run(fmt.Sprintf("valid_%d", i), func(t *testing.T) {
			checkValidDefinition(t, definitionWithField(field), true)
		})
	}

	tests := []struct {
		name   string
		field  map[string]any
		fieldP string
		reason string
	}{
		{
			name:   "now on non-timestamp",
			field:  map[string]any{"field": "f1", "type": "text", "action": "now"},
			fieldP: "fields[0].action",
			reason: "only valid for type timestamp",
		},
		{
			name:   "offset_now on non-timestamp",
			field:  map[string]any{"field": "f1", "type": "number", "action": "offset_now", "path": "x"},
			fieldP: "fields[0].action",
			reason: "only valid for type timestamp",
		},
		{
			name:   "unknown action",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "append"},
			fieldP: "fields[0].action",
			reason: "unknown action",
		},
		{
			name:   "now with path",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "now", "path": "startsAt"},
			fieldP: "fields[0].path",
			reason: "action now cannot be combined with path",
		},
		{
			name:   "now with value",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "now", "value": 5},
			fieldP: "fields[0].value",
			reason: "action now cannot be combined with value",
		},
		{
			name:   "now with value_template",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "now", "value_template": "{{ x }}"},
			fieldP: "fields[0].value_template",
			reason: "action now cannot be combined with value_template",
		},
		{
			name:   "offset_now without path",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "offset_now"},
			fieldP: "fields[0].path",
			reason: "action offset_now requires a non-empty string path",
		},
		{
			name:   "offset_now with empty path",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "offset_now", "path": ""},
			fieldP: "fields[0].path",
			reason: "action offset_now requires a non-empty string path",
		},
		{
			name:   "offset_now with list path",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "offset_now", "path": []any{"a"}},
			fieldP: "fields[0].path",
			reason: "action offset_now requires a non-empty string path",
		},
		{
			name:   "offset_now with value",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "offset_now", "path": "labels.sla", "value": 30},
			fieldP: "fields[0].value",
			reason: "action offset_now cannot be combined with value",
		},
		{
			name:   "offset_now with value_template",
			field:  map[string]any{"field": "f1", "type": "timestamp", "action": "offset_now", "path": "labels.sla", "value_template": "{{ x }}"},
			fieldP: "fields[0].value_template",
			reason: "action offset_now cannot be combined with value_template",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			def := definitionWithField(tc.field)
			checkInvalidDefinition(t, def, true, tc.fieldP, tc.reason)
			checkValidDefinition(t, def, false)
		})
	}
}

func TestValidateFieldSourcesExclusive(t *testing.T) {
	valid := []map[string]any{
		{"field": "f1", "type": "text", "path": "annotations.title"},
		{"field": "f1", "type": "text", "value": "constant"},
		{"field": "f1", "type": "text", "value_template": "{{ alert | labels_annotations_kv }}"},
	}
	for i, field := range valid {
		t.Run(fmt.Sprintf("valid_%d", i), func(t *testing.T) {
			checkValidDefinition(t, definitionWithField(field), true)
		})
	}

	invalid := []map[string]any{
		{"field": "f1", "type": "text", "value": "x", "path": "annotations.title"},
		{"field": "f1", "type": "text", "value": "x", "value_template": "{{ x }}"},
		{"field": "f1", "type": "text", "path": "annotations.title", "value_template": "{{ x }}"},
		{"field": "f1", "type": "text", "value": "x", "path": "annotations.title", "value_template": "{{ x }}"},
	}
	for i, field := range invalid {
		t.Run(fmt.Sprintf("invalid_%d", i), func(t *testing.T) {
			def := definitionWithField(field)
			checkInvalidDefinition(t, def, true, "fields[0]", "mutually exclusive")
			checkValidDefinition(t, def, false)
		})
	}
}

func TestValidateFieldPathsAndTemplate(t *testing.T) {
	checkValidDefinition(t, definitionWithField(map[string]any{"field": "f1", "type": "uuid", "path": []any{"fingerprint", "startsAt"}}), true)
	checkValidDefinition(t, definitionWithField(map[string]any{"field": "f1", "type": "uuid", "path": "fingerprint"}), true)
	checkValidDefinition(t, definitionWithField(map[string]any{"field": "f1", "type": "text", "path": "."}), true)
	checkValidDefinition(t, definitionWithField(map[string]any{"field": "f1", "type": "rich_text", "template": "alert_detail_dark_v2.html.j2"}), true)

	checkInvalidDefinition(t,
		definitionWithField(map[string]any{"field": "f1", "type": "text", "path": []any{"a", "b"}}),
		true, "fields[0].path", "only allowed for type uuid")
	checkInvalidDefinition(t,
		definitionWithField(map[string]any{"field": "f1", "type": "uuid", "path": []any{"fingerprint", 1}}),
		true, "fields[0].path", "must be strings")
	checkInvalidDefinition(t,
		definitionWithField(map[string]any{"field": "f1", "type": "uuid", "path": []any{}}),
		true, "fields[0].path", "must not be empty")
	checkInvalidDefinition(t,
		definitionWithField(map[string]any{"field": "f1", "type": "text", "path": ""}),
		true, "fields[0].path", "must not be empty")
	checkInvalidDefinition(t,
		definitionWithField(map[string]any{"field": "f1", "type": "text", "path": 123}),
		true, "fields[0].path", "must be a string or a list")
	checkInvalidDefinition(t,
		definitionWithField(map[string]any{"field": "f1", "type": "text", "template": "x.j2"}),
		true, "fields[0].template", "only valid for type rich_text")
}

func TestValidateTargetRequired(t *testing.T) {
	def := minimalDefinition()
	def["target"] = map[string]any{"app": "", "form_uuid": "FORM-XXXX"}
	checkInvalidDefinition(t, def, true, "target.app", "target.app is required")
	checkValidDefinition(t, def, false)

	def = minimalDefinition()
	def["target"] = map[string]any{"app": "cgzair_prod", "form_uuid": "   "}
	checkInvalidDefinition(t, def, true, "target.form_uuid", "target.form_uuid is required")
	checkValidDefinition(t, def, false)
}

func TestValidateEvents(t *testing.T) {
	valid := minimalDefinition()
	valid["events"] = map[string]any{
		"fired":    map[string]any{"action": "start_instance"},
		"resolved": map[string]any{"action": "update_instance", "fields": []any{"f1"}},
	}
	checkValidDefinition(t, valid, true)

	invalidAction := minimalDefinition()
	invalidAction["events"] = map[string]any{"fired": map[string]any{"action": "create_instance"}}
	checkInvalidDefinition(t, invalidAction, true, "events.fired.action", "unknown event action")
	checkValidDefinition(t, invalidAction, false)

	emptyField := minimalDefinition()
	emptyField["events"] = map[string]any{"resolved": map[string]any{"action": "update_instance", "fields": []any{"f1", ""}}}
	checkInvalidDefinition(t, emptyField, true, "events.resolved.fields[1]", "must not be empty")
	checkValidDefinition(t, emptyField, false)
}

func TestValidateDisplayColumns(t *testing.T) {
	valid64 := "a" + strings.Repeat("b", 63)
	valid := definitionWithDisplay(map[string]any{
		"federation_kind": "external_alert",
		"path_prefix":     "notify_data.yida_flow_bindings.k.data",
		"columns": []any{
			map[string]any{"column_key": "alert_title", "field": "f1", "render": "text", "position": 10},
			map[string]any{"column_key": "a1-b_2", "field": "f1", "render": "time"},
			map[string]any{"column_key": "a", "field": "f1", "render": "badge"},
			map[string]any{"column_key": valid64, "field": "f1", "render": "link"},
		},
	})
	checkValidDefinition(t, valid, true)
	checkValidDefinition(t, valid, false)

	itsm := definitionWithDisplay(map[string]any{"federation_kind": "itsm_ticket", "columns": []any{}})
	checkValidDefinition(t, itsm, true)

	toDisplay := func(col map[string]any) map[string]any {
		return definitionWithDisplay(map[string]any{"columns": []any{col}})
	}

	invalidKeys := []struct {
		name   string
		key    string
		reason string
	}{
		{"empty", "", "column_key is required"},
		{"uppercase start", "Alert_title", "must match"},
		{"digit start", "1alert", "must match"},
		{"underscore start", "_alert", "must match"},
		{"hyphen start", "-alert", "must match"},
		{"dot", "alert.title", "must match"},
		{"space", "alert title", "must match"},
		{"too long", "a" + strings.Repeat("b", 64), "must match"},
	}
	for _, tc := range invalidKeys {
		t.Run(tc.name, func(t *testing.T) {
			def := toDisplay(map[string]any{"column_key": tc.key})
			checkInvalidDefinition(t, def, true, "display.columns[0].column_key", tc.reason)
			checkValidDefinition(t, def, false)
		})
	}

	duplicate := definitionWithDisplay(map[string]any{
		"columns": []any{
			map[string]any{"column_key": "alert_title"},
			map[string]any{"column_key": "alert_sla"},
			map[string]any{"column_key": "alert_title"},
		},
	})
	checkInvalidDefinition(t, duplicate, true, "display.columns[2].column_key", "duplicate column_key")
	checkValidDefinition(t, duplicate, false)

	badRender := toDisplay(map[string]any{"column_key": "alert_title", "render": "number"})
	checkInvalidDefinition(t, badRender, true, "display.columns[0].render", "unknown render")
	checkValidDefinition(t, badRender, false)

	badKind := definitionWithDisplay(map[string]any{"federation_kind": "alert", "columns": []any{}})
	checkInvalidDefinition(t, badKind, true, "display.federation_kind", "unknown federation_kind")
	checkValidDefinition(t, badKind, false)
}

func TestValidationErrorString(t *testing.T) {
	ve := &ValidationError{Errors: []FieldError{
		{Field: "fields[0].type", Reason: "unknown type"},
		{Field: "", Reason: "bare reason"},
	}}
	msg := ve.Error()
	if !strings.Contains(msg, "fields[0].type: unknown type") || !strings.Contains(msg, "bare reason") {
		t.Fatalf("unexpected error string: %q", msg)
	}
	if (&ValidationError{}).Error() == "" {
		t.Fatalf("empty ValidationError should still render a message")
	}
}
