// Model layer defaults and validation.
//
// Layer definitions are stored in c_ci_type_layers and maintained through
// the model configuration API. The dictionary below is only used to
// backfill pre-existing model rows (layer IS NULL) and to seed the initial
// built-in layer definitions; afterwards the API is the source of truth.
package citype

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// TypeLayerDefault describes one built-in layer definition.
type TypeLayerDefault struct {
	Code, Name, NameEn, Color, DarkColor string
	Order                                int
}

// DefaultTypeLayers returns the built-in layer definitions.
func DefaultTypeLayers() []TypeLayerDefault {
	return []TypeLayerDefault{
		{Code: "L1", Name: "业务与产品", NameEn: "Business & products", Color: "#2D6D8C", DarkColor: "#73BCDC", Order: 10},
		{Code: "L2", Name: "应用与逻辑服务", NameEn: "Applications & logical services", Color: "#37795A", DarkColor: "#77C7A1", Order: 20},
		{Code: "L3", Name: "访问入口与路由", NameEn: "Access & routing", Color: "#76599A", DarkColor: "#B79BE6", Order: 30},
		{Code: "L4", Name: "部署与运行实例", NameEn: "Deployment & runtime instances", Color: "#A9542E", DarkColor: "#EF9A72", Order: 40},
		{Code: "L5", Name: "数据与中间件", NameEn: "Data & middleware", Color: "#287A76", DarkColor: "#67C6C0", Order: 50},
		{Code: "L6", Name: "计算与平台", NameEn: "Compute & platform", Color: "#576B8D", DarkColor: "#97B0DC", Order: 60},
		{Code: "L7", Name: "网络、存储与物理设施", NameEn: "Network, storage & facilities", Color: "#78674B", DarkColor: "#C9B488", Order: 70},
		{Code: "G", Name: "组织与责任", NameEn: "Organization & ownership", Color: "#874B69", DarkColor: "#D190B1", Order: 80},
		{Code: "O", Name: "可观测性与目标", NameEn: "Observability & objectives", Color: "#874B69", DarkColor: "#D190B1", Order: 90},
		{Code: "X", Name: "模板与复核区", NameEn: "Templates & review", Color: "#64748B", DarkColor: "#94A3B8", Order: 100},
	}
}

// IsDefaultTypeLayerCode reports whether code is one of the built-in layers.
func IsDefaultTypeLayerCode(code string) bool {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "L1", "L2", "L3", "L4", "L5", "L6", "L7", "G", "O", "X":
		return true
	}
	return false
}

const MaxLayerCodeLen = 16
const MaxLayerNameLen = 64

// NormalizeModelLayer validates a model layer code. Empty clears the layer.
func NormalizeModelLayer(raw string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		return "", nil
	}
	if value == "U" {
		return "", fmt.Errorf("%w: layer U is reserved for unclassified models", errs.ErrInvalid)
	}
	if len(value) > MaxLayerCodeLen || !validLayerCode(value) {
		return "", fmt.Errorf("%w: layer code must be 1-%d characters of A-Z, 0-9, _ or -", errs.ErrInvalid, MaxLayerCodeLen)
	}
	return value, nil
}

// NormalizeTypeLayerCode validates a layer dictionary code.
func NormalizeTypeLayerCode(raw string) (string, error) {
	code, err := NormalizeModelLayer(raw)
	if err != nil {
		return "", err
	}
	if code == "" {
		return "", fmt.Errorf("%w: layer code is required", errs.ErrInvalid)
	}
	return code, nil
}

func validLayerCode(code string) bool {
	for _, r := range code {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// NormalizeTypeLayerName validates and trims a layer display name.
func NormalizeTypeLayerName(raw string, required bool) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		if required {
			return "", fmt.Errorf("%w: layer name is required", errs.ErrInvalid)
		}
		return "", nil
	}
	if utf8.RuneCountInString(value) > MaxLayerNameLen {
		return "", fmt.Errorf("%w: layer name exceeds %d characters", errs.ErrInvalid, MaxLayerNameLen)
	}
	return value, nil
}

// NormalizeLayerColor validates a #RGB or #RRGGBB colour (empty is allowed when optional).
func NormalizeLayerColor(raw string, required bool) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		if required {
			return "", fmt.Errorf("%w: layer color is required", errs.ErrInvalid)
		}
		return "", nil
	}
	if !strings.HasPrefix(value, "#") {
		value = "#" + value
	}
	hex := value[1:]
	for _, r := range hex {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return "", fmt.Errorf("%w: layer color must be #RGB or #RRGGBB", errs.ErrInvalid)
		}
	}
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return "", fmt.Errorf("%w: layer color must be #RGB or #RRGGBB", errs.ErrInvalid)
	}
	return "#" + strings.ToUpper(hex), nil
}

// ModelLayerDefault returns the dictionary layer for an exact model code.
func ModelLayerDefault(name string) string {
	return modelLayerDefaults[name]
}

var modelLayerDefaults = map[string]string{
	"NIC":                            "L7",
	"RAM":                            "L7",
	"accounts":                       "G",
	"api_gateway_cluster":            "L3",
	"api_gateway_instance":           "L3",
	"app_cluster":                    "L4",
	"app_instance":                   "L4",
	"app_mw_cluster":                 "L4",
	"app_mw_instance":                "L4",
	"apple_profiles":                 "G",
	"application":                    "L2",
	"application_service":            "L2",
	"aps_mw_cluster":                 "L5",
	"aps_mw_instance":                "L5",
	"availability_zone":              "L6",
	"base_extend_model":              "X",
	"base_extend_model_with_monitor": "X",
	"base_model":                     "X",
	"base_model_with_monitor":        "X",
	"bigip":                          "L7",
	"biz":                            "L1",
	"breaker":                        "L7",
	"business_journey":               "L1",
	"business_service":               "L1",
	"cache":                          "L5",
	"cache_mw_cluster":               "L5",
	"cache_mw_instance":              "L5",
	"certificate":                    "L3",
	"circuit":                        "L7",
	"clickhouse":                     "L5",
	"cloud_project":                  "L6",
	"cluster":                        "L6",
	"container":                      "L4",
	"data_mw_cluster":                "L5",
	"data_mw_instance":               "L5",
	"database":                       "L5",
	"datacenter":                     "X",
	"db_cluster":                     "L5",
	"db_config":                      "L5",
	"dcim_idc":                       "L7",
	"dcim_rack":                      "L7",
	"dcim_region":                    "L7",
	"dcim_server_room":               "L7",
	"demo":                           "X",
	"demo111":                        "X",
	"demo111_call_demo111":           "X",
	"demoserver":                     "X",
	"department":                     "G",
	"deployment_group":               "L4",
	"dns_record":                     "L3",
	"docker":                         "L4",
	"domain":                         "L3",
	"dr_protection_group":            "L4",
	"duty_members":                   "G",
	"duty_schedule":                  "G",
	"env_monitor":                    "L7",
	"fc_switch":                      "L7",
	"firewall":                       "L7",
	"harddisk":                       "L7",
	"hello1111":                      "X",
	"host":                           "L6",
	"ipam":                           "X",
	"ipam_address":                   "L7",
	"ipam_scope":                     "L7",
	"ipam_subnet":                    "L7",
	"k8s_cluster":                    "L6",
	"k8s_namespace":                  "L4",
	"k8s_node":                       "L6",
	"k8s_workload":                   "L4",
	"kubernetes":                     "L6",
	"lb_cluster":                     "L3",
	"lb_instance":                    "L3",
	"load_balance":                   "L7",
	"logical_database":               "L5",
	"members":                        "G",
	"message_queue":                  "L5",
	"message_topic":                  "L5",
	"module":                         "L2",
	"mongo":                          "L5",
	"monitor_target":                 "O",
	"mq_broker":                      "L5",
	"mq_cluster":                     "L5",
	"myserver":                       "X",
	"mysql":                          "L5",
	"network_device":                 "L7",
	"newserver":                      "X",
	"opsinfo":                        "G",
	"oracle":                         "L5",
	"organization":                   "G",
	"panserver":                      "X",
	"pdu":                            "L7",
	"platform":                       "L6",
	"postgresql":                     "L5",
	"power_source":                   "L7",
	"product":                        "L1",
	"product_line":                   "L1",
	"product_team":                   "G",
	"redis":                          "L5",
	"resource_category":              "L1",
	"resource_pool":                  "L6",
	"router":                         "L7",
	"server":                         "L6",
	"service":                        "L1",
	"service_catalog":                "L1",
	"service_endpoint":               "L3",
	"service_instance":               "L4",
	"service_link":                   "L2",
	"sla":                            "G",
	"slo":                            "O",
	"storage_pool":                   "L7",
	"storage_volume":                 "L7",
	"switch":                         "L7",
	"team":                           "G",
	"ups":                            "L7",
	"virtual_platform":               "L6",
	"vmware":                         "L6",
	"vpc":                            "L7",
	"vserver":                        "L6",
}
