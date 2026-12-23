package apiscope

import (
	"strings"
	"testing"
)

func TestMachineCallable(t *testing.T) {
	cases := []struct {
		method, path string
		want         bool
	}{
		{"GET", "/v1/cmdb/ci/s", true},
		{"GET", "/v1/cmdb/audit/access", false},                     // 访问审计查询（admin）
		{"POST", "/v1/cmdb/ci/s", true},                             // 只读搜索
		{"POST", "/v1/cmdb/instances", true},                        // CMDB 实例写
		{"DELETE", "/v1/cmdb/instances/{id}", true},                 // CMDB 实例写（路由模式）
		{"POST", "/v1/cmdb/projection/v1/batches", true},            // CMDB 投影批次写
		{"POST", "/v1/cmdb/discovery/rules", false},                 // discovery 管理
		{"GET", "/v1/users", false},                                 // 管理员读
		{"POST", "/v1/operator-runs", false},                        // 高危执行
		{"GET", "/v1/apm/services", true},                           // 普通只读
		{"GET", "/v1/devices/{device_id}/shell/credentials", false}, // 凭据披露
		{"GET", "/v1/credential-types", false},                      // 凭据类型
		{"GET", "/v1/system-settings", false},                       // 管理员设置
		{"GET", "/v1/mcp/servers", false},                           // MCP 服务管理
		{"GET", "/v1/im/apps", false},                               // IM 应用管理（requireAdmin）
		{"GET", "/v1/topology/shadow-reconciliation", false},        // 影子对账（requireAdmin）
		{"GET", "/v1/alert-bindings/sync", true},                    // 告警表单绑定机器同步
		{"GET", "/v1/infra-sync/v1/devices", true},                  // 基础设施同步快照
		{"GET", "/v1/infra-sync/v1/network-devices", true},          // 网络设备同步快照
		{"GET", "/v1/infra-sync/v1/k8s/clusters", true},             // 基础设施同步快照
		{"GET", "/v1/infra-sync/v1/k8s/nodes", true},                // 基础设施同步快照
		{"GET", "/v1/infra-sync/v1/config", true},                   // 基础设施同步配置
		{"POST", "/v1/infra-sync/v1/requests/claim", true},          // 手动同步任务领取
		{"POST", "/v1/infra-sync/v1/requests/{id}/result", true},    // 手动同步任务结果
		{"GET", "/v1/infra-sync/settings", false},                   // 设置读仅控制台会话
		{"PUT", "/v1/infra-sync/settings", false},                   // 设置写仅控制台管理员
		{"POST", "/v1/infra-sync/requests", false},                  // 手动请求仅控制台管理员
	}
	for _, tc := range cases {
		op, ok := Lookup(ServiceManager, tc.method, tc.path)
		if strings.HasPrefix(tc.path, "/v1/cmdb/") {
			op, ok = Lookup(ServiceCMDB, tc.method, tc.path)
		}
		if !ok {
			// An unregistered route is denied by the machine surface. CMDB
			// exclusions are intentionally absent from the catalog; a manager
			// path or a case that expects a callable route is a fixture error.
			if tc.want || !strings.HasPrefix(tc.path, "/v1/cmdb/") {
				t.Fatalf("lookup %s %s", tc.method, tc.path)
			}
			continue
		}
		if got := MachineCallable(op); got != tc.want {
			t.Fatalf("%s %s machine_callable = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestMachineScopesCoverReviewedSurfaceOnly(t *testing.T) {
	scopes := MachineScopes()
	if len(scopes) == 0 {
		t.Fatal("MachineScopes returned nothing")
	}
	for _, want := range []string{"apm:read", "cmdb:read", "cmdb:write", "cmdb:projection", "alert-bindings:read", "infra-sync:read", "infra-sync:write"} {
		found := false
		for _, scope := range scopes {
			if scope == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("MachineScopes missing %s: %v", want, scopes)
		}
	}
	// Every manager scope must be a read except the reviewed connector
	// claim/result write scope; cmdb:write and cmdb:projection are the only
	// reviewed CMDB non-read scopes and no execute/delete scope may leak
	// through.
	for _, scope := range scopes {
		if !strings.HasSuffix(scope, ":read") && scope != "cmdb:write" && scope != "cmdb:projection" && scope != "infra-sync:write" {
			t.Fatalf("MachineScopes contains unreviewed scope %s", scope)
		}
	}
	// Credential, shell, settings and MCP-server management must stay
	// console-only even though their routes are reads.
	for _, forbidden := range []string{"credentials:read", "webshell:read", "settings:read", "mcp-servers:read", "im:read"} {
		for _, scope := range scopes {
			if scope == forbidden {
				t.Fatalf("MachineScopes must not contain %s", forbidden)
			}
		}
	}
}
