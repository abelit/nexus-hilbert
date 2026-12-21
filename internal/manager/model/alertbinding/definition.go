package alertbinding

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Definition is the mapping configuration shared by a binding draft and its
// published version snapshots. The row-level fields (key, name, enabled,
// priority) live on Binding and are not part of the definition.
type Definition struct {
	Match   Match    `json:"match"`
	Target  Target   `json:"target"`
	Fields  []Field  `json:"fields"`
	Events  Events   `json:"events"`
	Display *Display `json:"display,omitempty"`
}

// Match selects alerts for a binding. An empty Match matches every alert.
type Match struct {
	Receiver string           `json:"receiver,omitempty"`
	Labels   []LabelCondition `json:"labels,omitempty"`
}

// LabelCondition is one AND-ed predicate over an alert field path. Value is
// kept raw so validation can enforce the exact JSON type required by Op:
// string for eq/ne/regex, boolean for exists; in/not_in use Values instead.
type LabelCondition struct {
	Path   string          `json:"path"`
	Op     string          `json:"op"`
	Value  json.RawMessage `json:"value,omitempty"`
	Values []string        `json:"values,omitempty"`
}

// Target identifies the Yida app and form the binding writes to. App references
// a Morse config entry by name; no credentials live in the definition.
type Target struct {
	App             string `json:"app"`
	FormUUID        string `json:"form_uuid"`
	MessageTemplate string `json:"message_template,omitempty"`
}

// Field maps one alert property to one Yida form field.
type Field struct {
	Field         string `json:"field"`
	Label         string `json:"label,omitempty"`
	LabelEN       string `json:"label_en,omitempty"`
	Type          string `json:"type"`
	Path          any    `json:"path,omitempty"`
	Value         any    `json:"value,omitempty"`
	ValueTemplate string `json:"value_template,omitempty"`
	Template      string `json:"template,omitempty"`
	Default       any    `json:"default,omitempty"`
	Required      bool   `json:"required,omitempty"`
	Action        string `json:"action,omitempty"`
}

// Events selects which fields are sent for each alert lifecycle event.
type Events struct {
	Fired    EventSpec `json:"fired"`
	Resolved EventSpec `json:"resolved"`
}

// EventSpec describes the Yida write for one event. An empty Fields slice
// means all fields.
type EventSpec struct {
	Action string   `json:"action,omitempty"`
	Fields []string `json:"fields,omitempty"`
}

// Display optionally describes Hilbert display columns derived from this
// binding's field mappings.
type Display struct {
	FederationKind string          `json:"federation_kind,omitempty"`
	PathPrefix     string          `json:"path_prefix,omitempty"`
	Columns        []DisplayColumn `json:"columns,omitempty"`
}

// DisplayColumn is one derived Hilbert column.
type DisplayColumn struct {
	ColumnKey string `json:"column_key"`
	Field     string `json:"field,omitempty"`
	LabelZH   string `json:"label_zh,omitempty"`
	LabelEN   string `json:"label_en,omitempty"`
	Render    string `json:"render,omitempty"`
	Position  int    `json:"position,omitempty"`
}

// FieldError locates one definition validation failure.
type FieldError struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// ValidationError is returned by ValidateDefinition. It implements error so
// callers may either inspect Errors or return it directly.
type ValidationError struct {
	Errors []FieldError `json:"errors"`
}

func (e *ValidationError) Error() string {
	if len(e.Errors) == 0 {
		return "invalid alert binding definition"
	}
	parts := make([]string, 0, len(e.Errors))
	for _, fe := range e.Errors {
		if fe.Field != "" {
			parts = append(parts, fe.Field+": "+fe.Reason)
			continue
		}
		parts = append(parts, fe.Reason)
	}
	return "invalid alert binding definition: " + strings.Join(parts, "; ")
}

var (
	allowedFieldTypes = map[string]bool{
		"text":         true,
		"number":       true,
		"employee":     true,
		"multi_select": true,
		"table":        true,
		"timestamp":    true,
		"json":         true,
		"rich_text":    true,
		"uuid":         true,
	}
	allowedLabelOps = map[string]bool{
		"eq":     true,
		"ne":     true,
		"in":     true,
		"not_in": true,
		"regex":  true,
		"exists": true,
	}
	allowedEventActions = map[string]bool{
		"start_instance":  true,
		"update_instance": true,
	}
	allowedRenderModes = map[string]bool{
		"text":  true,
		"time":  true,
		"badge": true,
		"link":  true,
	}
	columnKeyRE = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
)

// ParseDefinition decodes a definition object, rejecting unknown keys and
// trailing JSON so typos cannot be silently ignored.
func ParseDefinition(raw []byte) (Definition, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return Definition{}, errors.New("definition must not be empty")
	}
	trimmed := bytes.TrimSpace(raw)
	if trimmed[0] != '{' {
		return Definition{}, errors.New("definition must be a JSON object")
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()

	var def Definition
	if err := dec.Decode(&def); err != nil {
		return Definition{}, err
	}

	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return Definition{}, errors.New("unexpected trailing JSON value")
		}
		return Definition{}, err
	}
	return def, nil
}

// ValidateDefinition checks a raw definition JSON document. When full is
// false (draft save) it only checks JSON shape: strict decoding with unknown
// keys rejected and the match label operator argument shape. Incomplete drafts
// (missing target, empty fields, incomplete field items, semantic errors) are
// accepted. When full is true (publish/preview) it additionally enforces all
// semantic rules. It returns nil when the definition is valid.
//
// Template existence (the template whitelist) is deliberately not validated
// here: templates live in nexus-morse and are checked on sync/preview there.
func ValidateDefinition(raw []byte, full bool) *ValidationError {
	def, err := ParseDefinition(raw)
	if err != nil {
		return &ValidationError{Errors: []FieldError{decodeFieldError(err)}}
	}

	errs := validateDefinition(&def, full)
	if len(errs) == 0 {
		return nil
	}
	return &ValidationError{Errors: errs}
}

func decodeFieldError(err error) FieldError {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Field != "" {
		return FieldError{Field: typeErr.Field, Reason: err.Error()}
	}
	const unknownPrefix = "json: unknown field "
	if strings.HasPrefix(err.Error(), unknownPrefix) {
		name := strings.Trim(err.Error()[len(unknownPrefix):], `"`)
		return FieldError{Field: name, Reason: err.Error()}
	}
	return FieldError{Field: "definition", Reason: err.Error()}
}

func validateDefinition(def *Definition, full bool) []FieldError {
	var errs []FieldError
	add := func(field, reason string) {
		errs = append(errs, FieldError{Field: field, Reason: reason})
	}

	for i := range def.Match.Labels {
		validateLabelCondition(&def.Match.Labels[i], i, full, add)
	}

	if !full {
		return errs
	}

	if strings.TrimSpace(def.Target.App) == "" {
		add("target.app", "target.app is required")
	}
	if strings.TrimSpace(def.Target.FormUUID) == "" {
		add("target.form_uuid", "target.form_uuid is required")
	}

	if len(def.Fields) == 0 {
		add("fields", "fields must not be empty")
	}
	for i := range def.Fields {
		validateField(def, i, add)
	}

	validateEventSpec("fired", def.Events.Fired, add)
	validateEventSpec("resolved", def.Events.Resolved, add)
	validateDisplay(def.Display, add)

	return errs
}

type addError func(field, reason string)

func validateLabelCondition(cond *LabelCondition, i int, full bool, add addError) {
	prefix := fmt.Sprintf("match.labels[%d]", i)
	if strings.TrimSpace(cond.Path) == "" {
		add(prefix+".path", "path is required")
	}

	valuePresent := len(cond.Value) > 0
	valuesPresent := cond.Values != nil

	switch cond.Op {
	case "":
		add(prefix+".op", "op is required")
	case "eq", "ne":
		if valuesPresent {
			add(prefix+".values", "values must not be set for op "+cond.Op)
		}
		if !valuePresent {
			add(prefix+".value", "value is required for op "+cond.Op)
			return
		}
		if _, ok := parseJSONString(cond.Value); !ok {
			add(prefix+".value", "value must be a string")
		}
	case "in", "not_in":
		if valuePresent {
			add(prefix+".value", "value must not be set for op "+cond.Op)
		}
		if len(cond.Values) == 0 {
			add(prefix+".values", "values must contain at least one item")
		}
	case "regex":
		if valuesPresent {
			add(prefix+".values", "values must not be set for op "+cond.Op)
		}
		if !valuePresent {
			add(prefix+".value", "value is required for op "+cond.Op)
			return
		}
		pattern, ok := parseJSONString(cond.Value)
		if !ok {
			add(prefix+".value", "value must be a string")
			return
		}
		if full {
			if _, err := regexp.Compile(pattern); err != nil {
				add(prefix+".value", "invalid regex: "+err.Error())
			}
		}
	case "exists":
		if valuesPresent {
			add(prefix+".values", "values must not be set for op "+cond.Op)
		}
		if !valuePresent {
			add(prefix+".value", "value is required for op "+cond.Op)
			return
		}
		if _, ok := parseJSONBool(cond.Value); !ok {
			add(prefix+".value", "value must be a boolean")
		}
	default:
		add(prefix+".op", fmt.Sprintf("unknown op %q", cond.Op))
	}
}

func validateField(def *Definition, i int, add addError) {
	f := &def.Fields[i]
	prefix := fmt.Sprintf("fields[%d]", i)

	if strings.TrimSpace(f.Field) == "" {
		add(prefix+".field", "field is required")
	}

	typeKnown := allowedFieldTypes[f.Type]
	switch {
	case f.Type == "":
		add(prefix+".type", "type is required")
	case !typeKnown:
		add(prefix+".type", fmt.Sprintf("unknown type %q", f.Type))
	}

	hasPath := f.Path != nil
	hasValue := f.Value != nil
	hasValueTemplate := f.ValueTemplate != ""

	sources := 0
	if hasPath {
		sources++
	}
	if hasValue {
		sources++
	}
	if hasValueTemplate {
		sources++
	}
	if sources > 1 {
		add(prefix, "value, path and value_template are mutually exclusive")
	}

	if hasPath {
		validateFieldPath(f, prefix, add)
	}

	if f.Template != "" && f.Type != "rich_text" {
		add(prefix+".template", "template is only valid for type rich_text")
	}

	switch f.Action {
	case "":
	case "now", "offset_now":
		if f.Type != "timestamp" {
			add(prefix+".action", "action is only valid for type timestamp")
		}
		if f.Action == "now" {
			if hasPath {
				add(prefix+".path", "action now cannot be combined with path")
			}
			if hasValue {
				add(prefix+".value", "action now cannot be combined with value")
			}
			if hasValueTemplate {
				add(prefix+".value_template", "action now cannot be combined with value_template")
			}
		} else {
			pathStr, pathIsString := f.Path.(string)
			if !hasPath || !pathIsString || strings.TrimSpace(pathStr) == "" {
				add(prefix+".path", "action offset_now requires a non-empty string path")
			}
			if hasValue {
				add(prefix+".value", "action offset_now cannot be combined with value")
			}
			if hasValueTemplate {
				add(prefix+".value_template", "action offset_now cannot be combined with value_template")
			}
		}
	default:
		add(prefix+".action", fmt.Sprintf("unknown action %q", f.Action))
	}

	if f.Type == "rich_text" {
		hasTemplate := strings.TrimSpace(f.Template) != ""
		hasMessageTemplate := strings.TrimSpace(def.Target.MessageTemplate) != ""
		if f.Path == nil && !hasTemplate && !hasMessageTemplate {
			add(prefix, "rich_text field requires path, template, or target.message_template")
		}
	}
}

func validateFieldPath(f *Field, prefix string, add addError) {
	switch p := f.Path.(type) {
	case string:
		if strings.TrimSpace(p) == "" {
			add(prefix+".path", "path must not be empty")
		}
	case []any:
		if f.Type != "uuid" {
			add(prefix+".path", "path list is only allowed for type uuid")
			return
		}
		validatePathList(p, prefix, add)
	case []string:
		if f.Type != "uuid" {
			add(prefix+".path", "path list is only allowed for type uuid")
			return
		}
		if len(p) == 0 {
			add(prefix+".path", "path list must not be empty")
			return
		}
		for _, item := range p {
			if strings.TrimSpace(item) == "" {
				add(prefix+".path", "path list items must not be empty")
				return
			}
		}
	default:
		add(prefix+".path", "path must be a string or a list of strings")
	}
}

func validatePathList(items []any, prefix string, add addError) {
	if len(items) == 0 {
		add(prefix+".path", "path list must not be empty")
		return
	}
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			add(prefix+".path", "path list items must be strings")
			return
		}
		if strings.TrimSpace(s) == "" {
			add(prefix+".path", "path list items must not be empty")
			return
		}
	}
}

func validateEventSpec(name string, spec EventSpec, add addError) {
	prefix := "events." + name
	if spec.Action != "" && !allowedEventActions[spec.Action] {
		add(prefix+".action", fmt.Sprintf("unknown event action %q", spec.Action))
	}
	for i, field := range spec.Fields {
		if strings.TrimSpace(field) == "" {
			add(fmt.Sprintf("%s.fields[%d]", prefix, i), "field must not be empty")
		}
	}
}

func validateDisplay(display *Display, add addError) {
	if display == nil {
		return
	}
	switch display.FederationKind {
	case "", "external_alert", "itsm_ticket":
	default:
		add("display.federation_kind", fmt.Sprintf("unknown federation_kind %q", display.FederationKind))
	}

	seen := make(map[string]int, len(display.Columns))
	for i, col := range display.Columns {
		prefix := fmt.Sprintf("display.columns[%d]", i)
		if col.ColumnKey == "" {
			add(prefix+".column_key", "column_key is required")
		} else if !columnKeyRE.MatchString(col.ColumnKey) {
			add(prefix+".column_key", "column_key must match ^[a-z][a-z0-9_-]{0,63}$")
		} else if prev, dup := seen[col.ColumnKey]; dup {
			add(prefix+".column_key", fmt.Sprintf("duplicate column_key %q (first used at index %d)", col.ColumnKey, prev))
		} else {
			seen[col.ColumnKey] = i
		}

		if col.Render != "" && !allowedRenderModes[col.Render] {
			add(prefix+".render", fmt.Sprintf("unknown render %q", col.Render))
		}
	}
}

func parseJSONString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return "", false
	}
	return s, true
}

func parseJSONBool(raw json.RawMessage) (bool, bool) {
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}
