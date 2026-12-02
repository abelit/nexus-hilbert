package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/basetool"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tunnel"
)

// newRestartServiceToolFor builds the restart_service BaseTool backed
// by a fake caller + fake resolver. Mirrors the host_files test
// helper so the two tools share their wiring fixtures.
func newRestartServiceToolFor(t *testing.T, resolver hostFilesDeviceResolver, fc *fakeCaller) *RestartServiceTool {
	t.Helper()
	return &RestartServiceTool{caller: fc, resolver: resolver}
}

func TestRestartServiceTool_Info(t *testing.T) {
	tool := newRestartServiceToolFor(t, &fakeHostFilesResolver{}, &fakeCaller{})
	info, err := tool.Info(context.Background())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.Name != ToolNameRestartService {
		t.Errorf("Name = %q, want %q", info.Name, ToolNameRestartService)
	}
	// Class="write" is the contract — the ReviewGate decorator switches
	// on this exact value to gate the call. Regression-protect it here
	// so a future refactor can't downgrade to "read" silently.
	if info.Class != "write" {
		t.Errorf("Class = %q, want write (mutating skill must trigger review)", info.Class)
	}
	if info.Description == "" {
		t.Errorf("Description empty")
	}
	if info.WhenToUse == "" {
		t.Errorf("WhenToUse empty — requires it separated from Description")
	}
	if !strings.Contains(strings.ToLower(info.WhenToUse), "reviewer") {
		t.Errorf("WhenToUse should warn the LLM about the reviewer flow: %q", info.WhenToUse)
	}
	var schema map[string]any
	if err := json.Unmarshal(info.Parameters, &schema); err != nil {
		t.Errorf("Parameters not valid JSON: %v", err)
	}
	if _, ok := schema["properties"]; !ok {
		t.Errorf("Parameters has no properties: %+v", schema)
	}
	// The JSON Schema enum is the structured form of the allow-list; we
	// duplicate the literal in code (AllowedRestartServices) for the
	// runtime check. Verify both are non-empty and consistent.
	if len(AllowedRestartServices) == 0 {
		t.Errorf("AllowedRestartServices is empty")
	}
}

func TestRestartServiceTool_RoundTrip(t *testing.T) {
	fc := &fakeCaller{
		respBody: mustMarshal(tunnel.RestartServiceResponse{
			Service:   "nginx",
			Restarted: true,
			Mocked:    true,
		}),
	}
	resolver := &fakeHostFilesResolver{mapping: map[uint64]uint64{1: 7}}
	tool := newRestartServiceToolFor(t, resolver, fc)

	out, err := tool.InvokableRun(context.Background(), `{"device_id":1,"service":"nginx","reason":"502 spike"}`)
	if err != nil {
		t.Fatalf("InvokableRun: %v", err)
	}
	if fc.lastID != 7 {
		t.Errorf("caller invoked with edge id %d, want 7", fc.lastID)
	}
	if fc.lastName != tunnel.MethodRestartService {
		t.Errorf("method = %q, want %q", fc.lastName, tunnel.MethodRestartService)
	}
	var sentReq tunnel.RestartServiceRequest
	if err := json.Unmarshal(fc.lastBody, &sentReq); err != nil {
		t.Fatalf("decode lastBody: %v", err)
	}
	if sentReq.Service != "nginx" {
		t.Errorf("sent service = %q, want nginx", sentReq.Service)
	}
	if sentReq.Reason != "502 spike" {
		t.Errorf("sent reason = %q, want '502 spike'", sentReq.Reason)
	}

	var env restartServiceResultEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode out: %v", err)
	}
	if env.DeviceID != 1 {
		t.Errorf("env.DeviceID = %d, want 1", env.DeviceID)
	}
	if env.Service != "nginx" || !env.Restarted || !env.Mocked {
		t.Errorf("env = %+v, want service=nginx, Restarted/Mocked = true", env)
	}
}

func TestRestartServiceTool_CanonicalizesService(t *testing.T) {
	// "Nginx.Service" with mixed-case + suffix should canonicalize to
	// "nginx" for both the allow-list check AND the wire body.
	fc := &fakeCaller{respBody: mustMarshal(tunnel.RestartServiceResponse{Service: "nginx", Restarted: true, Mocked: true})}
	resolver := &fakeHostFilesResolver{mapping: map[uint64]uint64{1: 7}}
	tool := newRestartServiceToolFor(t, resolver, fc)

	if _, err := tool.InvokableRun(context.Background(), `{"device_id":1,"service":"Nginx.SERVICE"}`); err != nil {
		t.Fatalf("InvokableRun: %v", err)
	}
	var sentReq tunnel.RestartServiceRequest
	if err := json.Unmarshal(fc.lastBody, &sentReq); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if sentReq.Service != "nginx" {
		t.Errorf("canonicalised service = %q, want nginx", sentReq.Service)
	}
}

func TestRestartServiceTool_AcceptsWindowsServiceNames(t *testing.T) {
	// Windows service names are case-insensitive (W3SVC is the canonical
	// spelling). Every casing must pass the production validation boundary
	// (basetool.WithValidation) and reach the tunnel caller instead of
	// being rejected by the schema or the runtime allow-list.
	for _, service := range []string{"W3SVC", "w3svc", "W3Svc"} {
		t.Run(service, func(t *testing.T) {
			fc := &fakeCaller{respBody: mustMarshal(tunnel.RestartServiceResponse{Service: "w3svc", Restarted: true})}
			resolver := &fakeHostFilesResolver{mapping: map[uint64]uint64{1: 7}}
			tool := basetool.WithValidation(newRestartServiceToolFor(t, resolver, fc))

			if _, err := tool.InvokableRun(context.Background(), fmt.Sprintf(`{"device_id":1,"service":%q}`, service)); err != nil {
				t.Fatalf("InvokableRun(service=%q): %v", service, err)
			}
			if fc.lastID != 7 {
				t.Errorf("caller invoked with edge id %d, want 7", fc.lastID)
			}
			if fc.lastName != tunnel.MethodRestartService {
				t.Errorf("method = %q, want %q", fc.lastName, tunnel.MethodRestartService)
			}
			var sentReq tunnel.RestartServiceRequest
			if err := json.Unmarshal(fc.lastBody, &sentReq); err != nil {
				t.Fatalf("decode lastBody: %v", err)
			}
			if sentReq.Service != "w3svc" {
				t.Errorf("sent service = %q, want w3svc", sentReq.Service)
			}
		})
	}
}

func TestRestartServiceTool_ValidatedAcceptsMixedCaseLinuxService(t *testing.T) {
	// Companion to TestRestartServiceTool_CanonicalizesService: the
	// mixed-case form must also survive the production validation boundary,
	// not only the naked tool.
	fc := &fakeCaller{respBody: mustMarshal(tunnel.RestartServiceResponse{Service: "nginx", Restarted: true})}
	resolver := &fakeHostFilesResolver{mapping: map[uint64]uint64{1: 7}}
	tool := basetool.WithValidation(newRestartServiceToolFor(t, resolver, fc))

	if _, err := tool.InvokableRun(context.Background(), `{"device_id":1,"service":"NGINX"}`); err != nil {
		t.Fatalf("InvokableRun: %v", err)
	}
	var sentReq tunnel.RestartServiceRequest
	if err := json.Unmarshal(fc.lastBody, &sentReq); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if sentReq.Service != "nginx" {
		t.Errorf("canonicalised service = %q, want nginx", sentReq.Service)
	}
}

func TestRestartServiceTool_SchemaPatternMatchesAllowList(t *testing.T) {
	// The schema pattern is the structured allow-list the LLM sees; the
	// runtime set is derived from AllowedRestartServices. Assert the
	// pattern is built from the slice and accepts every entry in any case
	// while rejecting an unknown service.
	var schema struct {
		Properties struct {
			Service struct {
				Enum    []string `json:"enum"`
				Pattern string   `json:"pattern"`
			} `json:"service"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(RestartServiceSchema, &schema); err != nil {
		t.Fatalf("RestartServiceSchema not valid JSON: %v", err)
	}
	if schema.Properties.Service.Pattern == "" {
		t.Fatalf("schema service has no pattern: %s", RestartServiceSchema)
	}
	if len(schema.Properties.Service.Enum) != 0 {
		t.Errorf("schema must not use a case-sensitive enum, got %v", schema.Properties.Service.Enum)
	}
	if want := RestartServicePattern(); schema.Properties.Service.Pattern != want {
		t.Errorf("schema pattern = %q, want %q (must be derived from AllowedRestartServices)",
			schema.Properties.Service.Pattern, want)
	}
	re, err := regexp.Compile(schema.Properties.Service.Pattern)
	if err != nil {
		t.Fatalf("schema pattern does not compile: %v", err)
	}
	hasW3SVC := false
	for _, s := range AllowedRestartServices {
		if s == "w3svc" {
			hasW3SVC = true
		}
		if strings.ToLower(s) != s {
			t.Errorf("AllowedRestartServices entry %q must be lowercase for case-insensitive lookup", s)
		}
		if !re.MatchString(s) {
			t.Errorf("schema pattern %q rejects allow-listed service %q", schema.Properties.Service.Pattern, s)
		}
		if !re.MatchString(strings.ToUpper(s)) {
			t.Errorf("schema pattern %q rejects uppercase form of %q", schema.Properties.Service.Pattern, s)
		}
	}
	if !hasW3SVC {
		t.Errorf("AllowedRestartServices %v missing w3svc", AllowedRestartServices)
	}
	if re.MatchString("spooler") {
		t.Errorf("schema pattern %q must reject unknown service spooler", schema.Properties.Service.Pattern)
	}
}

func TestRestartServicePatternMatchesAllowList(t *testing.T) {
	// RestartServicePattern is the single source of truth shared by the
	// main BaseTool schema and the external MCP surface. It must accept
	// every allow-list entry in lower, upper and title case while
	// rejecting unknown services.
	pattern := RestartServicePattern()
	if pattern == "" {
		t.Fatal("RestartServicePattern returned empty pattern")
	}
	if want := buildRestartServicePattern(AllowedRestartServices); pattern != want {
		t.Errorf("RestartServicePattern() = %q, want %q", pattern, want)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatalf("RestartServicePattern does not compile: %v", err)
	}
	for _, s := range AllowedRestartServices {
		title := strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
		for _, form := range []string{strings.ToLower(s), strings.ToUpper(s), title} {
			if !re.MatchString(form) {
				t.Errorf("pattern %q rejects allow-listed service %q", pattern, form)
			}
		}
	}
	if re.MatchString("spooler") {
		t.Errorf("pattern %q must reject unknown service spooler", pattern)
	}
}

func TestRestartServiceTool_RejectsOutOfList(t *testing.T) {
	tool := newRestartServiceToolFor(t, &fakeHostFilesResolver{mapping: map[uint64]uint64{1: 7}}, &fakeCaller{})
	_, err := tool.InvokableRun(context.Background(), `{"device_id":1,"service":"sshd"}`)
	if err == nil {
		t.Fatalf("expected allow-list rejection")
	}
	if !strings.Contains(err.Error(), "not in allow-list") {
		t.Errorf("error should mention allow-list: %v", err)
	}
}

func TestRestartServiceTool_MissingDeviceID(t *testing.T) {
	tool := newRestartServiceToolFor(t, &fakeHostFilesResolver{}, &fakeCaller{})
	_, err := tool.InvokableRun(context.Background(), `{"service":"nginx"}`)
	if err == nil {
		t.Fatalf("expected error for missing device_id")
	}
	if !strings.Contains(err.Error(), "device_id") {
		t.Errorf("error should mention device_id, got: %v", err)
	}
}

func TestRestartServiceTool_MissingService(t *testing.T) {
	tool := newRestartServiceToolFor(t, &fakeHostFilesResolver{mapping: map[uint64]uint64{1: 7}}, &fakeCaller{})
	_, err := tool.InvokableRun(context.Background(), `{"device_id":1}`)
	if err == nil {
		t.Fatalf("expected error for missing service")
	}
	if !strings.Contains(err.Error(), "service") {
		t.Errorf("error should mention service, got: %v", err)
	}
}

func TestRestartServiceTool_UnlinkedDevice(t *testing.T) {
	tool := newRestartServiceToolFor(t, &fakeHostFilesResolver{mapping: map[uint64]uint64{}}, &fakeCaller{})
	_, err := tool.InvokableRun(context.Background(), `{"device_id":42,"service":"nginx"}`)
	if err == nil {
		t.Fatalf("expected error for unlinked device_id")
	}
	if !strings.Contains(err.Error(), "no host-edge link") {
		t.Errorf("error should mention missing junction: %v", err)
	}
}

func TestRestartServiceTool_DispatchError(t *testing.T) {
	fc := &fakeCaller{respErr: errs.ErrEdgeOffline}
	resolver := &fakeHostFilesResolver{mapping: map[uint64]uint64{1: 7}}
	tool := newRestartServiceToolFor(t, resolver, fc)

	_, err := tool.InvokableRun(context.Background(), `{"device_id":1,"service":"nginx"}`)
	if err == nil {
		t.Fatalf("expected dispatch error")
	}
	if !errors.Is(err, errs.ErrEdgeOffline) {
		t.Errorf("err should wrap ErrEdgeOffline: %v", err)
	}
}

func TestRestartServiceTool_NilCaller(t *testing.T) {
	tool := &RestartServiceTool{caller: nil, resolver: &fakeHostFilesResolver{}}
	_, err := tool.InvokableRun(context.Background(), `{"device_id":1,"service":"nginx"}`)
	if err == nil || !strings.Contains(err.Error(), "caller") {
		t.Errorf("expected caller-not-configured error, got %v", err)
	}
}

func TestAppendRestartServiceTool_NilDepsReturnsUnchanged(t *testing.T) {
	got := AppendRestartServiceTool(nil, nil, nil, nil, nil)
	if got != nil {
		t.Errorf("expected nil-deps to return unchanged slice, got len=%d", len(got))
	}
}
