package ci

import (
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

func lineageInactive(s string) bool {
	switch strings.ToLower(s) {
	case "retired", "deprecated", "offline", "inactive", "disabled", "decommissioned", "deleted", "archived", "recycled", "out_of_use":
		return true
	}
	return false
}

type lineageSlot struct {
	id               model.ID
	incoming         bool
	predicate, other string
}

func (g *Lineage) classify(visited map[lineageVisit]bool) {
	nodes := make(map[model.ID]LineageNode, len(g.Nodes))
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	links := map[lineageSlot]bool{}
	carriers := map[model.ID]int{}
	legacy := map[model.ID]model.ID{}
	for _, e := range g.Edges {
		if e.Mapping {
			legacy[e.Target] = e.Source
			continue
		}
		links[lineageSlot{e.Source, false, e.Predicate, nodes[e.Target].Model}] = true
		links[lineageSlot{e.Target, true, e.Predicate, nodes[e.Source].Model}] = true
		if e.Predicate == "RUNS_ON" {
			carriers[e.Source]++
		}
	}
	for i := range g.Edges {
		e := &g.Edges[i]
		if e.Mapping {
			e.Status = "mapping"
			continue
		}
		a, b := nodes[e.Source], nodes[e.Target]
		if e.Unconfigured || (a.Model == "members" && e.Predicate == "POWERED_BY") {
			e.Reasons = append(e.Reasons, "rule")
		}
		switch e.Evidence {
		case "inference":
			e.Reasons = append(e.Reasons, "inference")
		case "legacy", "manual", "import", "discovery", "manager", "collector:autodiscovery", "system:ipam":
		default:
			e.Reasons = append(e.Reasons, "source")
		}
		if e.Stance != "" && e.Stance != "asserted" && e.Stance != "positive" {
			e.Reasons = append(e.Reasons, "stance")
		}
		if a.Disabled || b.Disabled || lineageInactive(a.State) || lineageInactive(b.State) {
			e.Reasons = append(e.Reasons, "inactive")
		}
		env := a.Environment
		switch e.Predicate {
		case "CALLS":
			if e.ObservedAt == nil || e.Evidence == "" || e.Evidence == "legacy" || e.Evidence == "inference" {
				e.Reasons = append(e.Reasons, "observation")
			}
		case "CONNECTS_TO":
			e.Reasons = append(e.Reasons, "connection")
		case "POWERED_BY":
			if a.Model == "dcim_rack" {
				e.Reasons = append(e.Reasons, "rack")
			}
		case "RUNS_ON":
			if a.Model == "app_instance" || a.Model == "service_instance" || a.Model == "mq_broker" {
				if carriers[a.ID] > 1 {
					e.Reasons = append(e.Reasons, "multiple")
				}
				if old, ok := legacy[a.ID]; ok {
					if env == "" {
						env = nodes[old].Environment
					}
					if b.Model == "host" && links[lineageSlot{old, false, "RUNS_ON", "container"}] {
						e.Reasons = append(e.Reasons, "container")
					}
				}
			}
		}
		if env != "" && b.Environment != "" && env != b.Environment {
			e.Reasons = append(e.Reasons, "environment")
		}
		e.Status = "established"
		if len(e.Reasons) > 0 {
			e.Status = "pending"
		}
	}
	// A partial graph cannot prove absence. Pending records count as present
	// for coverage, but are never upgraded to established.
	if g.Truncated || g.Filtered {
		return
	}
	for _, n := range g.Nodes {
		checkAny := func(rule string, incoming bool, options ...[2]string) {
			if len(options) == 0 {
				return
			}
			upstream := incoming != (options[0][0] == "HAS_LOCATION")
			if !visited[lineageVisit{n.ID, upstream}] {
				return
			}
			var preds, targets []string
			for _, option := range options {
				preds = appendUnique(preds, option[0])
				for _, target := range strings.Split(option[1], "|") {
					targets = appendUnique(targets, target)
					if links[lineageSlot{n.ID, incoming, option[0], target}] {
						return
					}
				}
			}
			g.Gaps = append(g.Gaps, LineageGap{
				CIID: n.ID, Rule: rule, Predicate: strings.Join(preds, "|"),
				Target: strings.Join(targets, "|"), Incoming: incoming,
			})
		}
		check := func(rule string, incoming bool, predicate, other string) {
			checkAny(rule, incoming, [2]string{predicate, other})
		}
		// Core stages of model-relations.json and aiops_resilience.json. These checks describe missing records,
		// not mandatory business dependencies or inferred candidate endpoints.
		switch n.Model {
		case "biz":
			check("R001", false, "HAS_BELONGING", "product_line")
		case "product_line":
			check("R001", true, "HAS_BELONGING", "biz")
			check("R002", false, "HAS_BELONGING", "product")
		case "product":
			check("R002", true, "HAS_BELONGING", "product_line")
			check("R003", false, "HAS_BELONGING", "business_service")
		case "business_service":
			check("R003", true, "HAS_BELONGING", "product")
			check("R005", false, "CONTAINS", "application_service")
		case "application":
			check("R004", false, "CONTAINS", "application_service")
		case "application_service":
			check("R004", true, "CONTAINS", "application")
			check("R005", true, "CONTAINS", "business_service")
			check("R011", false, "DEPLOYED_TO", "deployment_group")
			check("R016", true, "CALLS", "application_service")
			check("R016", false, "CALLS", "application_service")
		case "deployment_group":
			check("R011", true, "DEPLOYED_TO", "application_service")
			if !links[lineageSlot{n.ID, false, "DEPLOYED_TO", "k8s_workload"}] {
				check("R012", false, "HAS_MEMBER", "service_instance")
			}
		case "k8s_workload":
			check("R034", false, "HAS_INSTANCE", "service_instance")
			check("R035", false, "DEPLOYED_TO", "k8s_cluster")
		case "service_instance":
			if !links[lineageSlot{n.ID, true, "HAS_INSTANCE", "k8s_workload"}] {
				check("R012", true, "HAS_MEMBER", "deployment_group")
			}
			check("R037/041/043/044", false, "RUNS_ON", "k8s_node|container|host|app_mw_instance")
		case "mq_cluster":
			check("R169", false, "HAS_MEMBER", "mq_broker")
		case "mq_broker":
			check("R169", true, "HAS_MEMBER", "mq_cluster")
			check("R171/172/173", false, "RUNS_ON", "host|container|k8s_node")
		case "dr_protection_group":
			check("R177–183", false, "HAS_MEMBER", "deployment_group|db_cluster|database|cache_mw_cluster|cache|mq_cluster|message_queue")
		case "cache_mw_cluster":
			check("R092", false, "HAS_MEMBER", "cache_mw_instance")
		case "cache_mw_instance":
			check("R092", true, "HAS_MEMBER", "cache_mw_cluster")
			check("R093/194/195", false, "RUNS_ON", "host|container|k8s_node")
		case "db_cluster":
			check("R063", false, "CONTAINS", "database")
		case "database":
			checkAny("R065/R068/R071/R112", false,
				[2]string{"RUNS_ON", "host"}, [2]string{"DEPLOYED_TO", "platform"},
				[2]string{"HAS_INSTANCE", "service_instance"}, [2]string{"DEPENDS_ON", "storage_volume"})
		case "cache":
			checkAny("R066/R069/R072", false,
				[2]string{"RUNS_ON", "host"}, [2]string{"DEPLOYED_TO", "platform"},
				[2]string{"HAS_INSTANCE", "service_instance"})
		case "message_queue":
			checkAny("R067/R070/R073", false,
				[2]string{"RUNS_ON", "host"}, [2]string{"DEPLOYED_TO", "platform"},
				[2]string{"HAS_INSTANCE", "service_instance"})
		case "message_topic":
			check("R077/R170", true, "CONTAINS", "message_queue|mq_cluster")
		case "logical_database":
			check("R074/R075", true, "CONTAINS", "db_cluster|database")
		case "container":
			check("R042", false, "RUNS_ON", "host")
		case "k8s_node":
			check("R036", false, "DEPLOYED_TO", "k8s_cluster")
			check("R038", false, "RUNS_ON", "host")
		case "host":
			switch n.HostKind {
			case "virtual_machine":
				check("R045", false, "RUNS_ON", "host")
				check("R047", false, "DEPLOYED_TO", "platform")
			case "cloud_instance":
				check("R047", false, "DEPLOYED_TO", "platform")
			case "physical_server":
				check("R052", true, "HAS_LOCATION", "dcim_rack")
			}
		case "dcim_rack":
			check("R051", true, "HAS_LOCATION", "dcim_server_room")
		case "dcim_server_room":
			check("R050", true, "HAS_LOCATION", "dcim_idc")
		case "dcim_idc":
			check("R049", true, "HAS_LOCATION", "dcim_region")
		}
	}
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
