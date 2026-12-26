// Model layer defaults come from the unified AIOps dictionary.
//
// They are only used to backfill pre-existing rows (layer IS NULL) and to
// seed AIOps catalogue-created models. After that the model configuration
// API owns the value; an operator can change or clear it.
package citype

import (
	"fmt"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// ValidModelLayers is the closed set of architectural layer keys.
var ValidModelLayers = map[string]bool{
	"L1": true,
	"L2": true,
	"L3": true,
	"L4": true,
	"L5": true,
	"L6": true,
	"L7": true,
	"G":  true,
	"O":  true,
	"X":  true,
}

// NormalizeModelLayer trims and validates a layer key. An empty value clears the layer.
func NormalizeModelLayer(raw string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		return "", nil
	}
	if !ValidModelLayers[value] {
		return "", fmt.Errorf("%w: layer must be one of L1-L7, G, O, X", errs.ErrInvalid)
	}
	return value, nil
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
