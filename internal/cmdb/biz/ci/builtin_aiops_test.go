package ci

import "testing"

func TestHostPlatformBuiltinModelsExposeKindsAndChoices(t *testing.T) {
	models := map[string]BuiltinModelSpec{}
	for _, spec := range HostPlatformBuiltinModels() {
		models[spec.Name] = spec
	}
	for _, name := range []string{string(ModelHost), string(ModelPlatform), string(ModelCluster)} {
		if _, ok := models[name]; !ok {
			t.Fatalf("model %s is missing", name)
		}
	}

	host := models[string(ModelHost)]
	if host.UniqueKey != "uuid" || host.ShowKey != "name" {
		t.Fatalf("host identity = %q/%q", host.UniqueKey, host.ShowKey)
	}
	if !containsString(host.LegacyUniqueKeys, AttrHostUUID) {
		t.Fatalf("host legacy unique keys = %v, want %s", host.LegacyUniqueKeys, AttrHostUUID)
	}
	attrs := map[string]BuiltinAttributeSpec{}
	for _, attr := range host.Attributes {
		attrs[attr.Name] = attr
	}
	for _, want := range []string{AttrHostKind, AttrTenancy, AttrHostUUID, "environment", "owner_team", "criticality", "lifecycle_status"} {
		if _, ok := attrs[want]; !ok {
			t.Fatalf("host does not declare %s", want)
		}
	}
	kind := attrs[AttrHostKind]
	if !kind.Required || len(kind.Choices) != 3 {
		t.Fatalf("host_kind spec = %+v, want required with three choices", kind)
	}
	if wantValues := map[string]bool{"physical_server": true, "virtual_machine": true, "cloud_instance": true}; true {
		for _, c := range kind.Choices {
			delete(wantValues, c.Value)
		}
		if len(wantValues) != 0 {
			t.Fatalf("host_kind missing choices: %v", wantValues)
		}
	}
	if attrs[AttrHostUUID].Ownership == "" {
		t.Fatal("host_uuid must carry an ownership policy")
	}
}

func TestHostPlatformBuiltinRelationsCoverCoreGraph(t *testing.T) {
	type pair struct{ parent, child, rel string }
	want := map[pair]bool{
		{string(ModelHost), string(ModelHost), "RUNS_ON"}:             true,
		{string(ModelHost), string(ModelPlatform), "DEPLOYED_TO"}:     true,
		{string(ModelCluster), string(ModelPlatform), "DEPLOYED_TO"}:  true,
		{string(ModelHost), string(ModelCluster), "DEPLOYED_TO"}:      true,
		{"dcim_rack", string(ModelHost), "HAS_LOCATION"}:              true,
		{"service_instance", string(ModelHost), "RUNS_ON"}:            true,
		{"application_service", string(ModelPlatform), "DEPLOYED_TO"}: true,
		{"application_service", string(ModelCluster), "DEPLOYED_TO"}:  true,
	}
	got := map[pair]bool{}
	for _, rel := range HostPlatformBuiltinRelations() {
		got[pair{rel.ParentModel, rel.ChildModel, rel.RelationTypeName}] = true
	}
	for _, rel := range AIOpsCrossBuiltinRelations() {
		got[pair{rel.ParentModel, rel.ChildModel, rel.RelationTypeName}] = true
	}
	for key := range want {
		if !got[key] {
			t.Fatalf("missing relation %s -> %s (%s)", key.parent, key.child, key.rel)
		}
	}
	for _, rel := range HostPlatformBuiltinRelations() {
		if rel.ParentModel == string(ModelHost) && rel.ChildModel == string(ModelHost) && rel.RelationTypeName == "RUNS_ON" {
			if !rel.AllowSelf {
				t.Fatal("host self RUNS_ON must allow self pair")
			}
		}
	}
}

func TestK8sAndDependencyBuiltinSpecs(t *testing.T) {
	models := map[string]BuiltinModelSpec{}
	for _, spec := range append(K8sBuiltinModels(), DependencyBuiltinModels()...) {
		models[spec.Name] = spec
	}
	for name, legacy := range map[string]string{
		string(ModelK8sCluster):   "external_id",
		string(ModelK8sNode):      AttrNodeUID,
		string(ModelK8sWorkload):  AttrWorkloadUID,
		string(ModelDatabase):     AttrDatabaseCode,
		string(ModelCache):        AttrCacheCode,
		string(ModelMessageQueue): AttrMQCode,
	} {
		spec, ok := models[name]
		if !ok {
			t.Fatalf("model %s missing", name)
		}
		if spec.UniqueKey != "uuid" || spec.ShowKey != "name" {
			t.Fatalf("%s identity = %q/%q", name, spec.UniqueKey, spec.ShowKey)
		}
		if !containsString(spec.LegacyUniqueKeys, legacy) {
			t.Fatalf("%s legacy unique keys = %v, want %s", name, spec.LegacyUniqueKeys, legacy)
		}
		for _, attr := range spec.Attributes {
			if attr.Name == "source_system" && attr.Ownership != "source_owned" {
				t.Fatalf("%s source_system ownership = %q", name, attr.Ownership)
			}
		}
	}
	node := models[string(ModelK8sNode)]
	for _, attr := range node.Attributes {
		if attr.Name == "observed_at" && attr.ValueType != "3" {
			t.Fatalf("k8s_node observed_at type = %q", attr.ValueType)
		}
	}

	pairs := map[string]bool{}
	for _, rel := range append(K8sBuiltinRelations(), DependencyBuiltinRelations()...) {
		pairs[rel.ParentModel+"->"+rel.ChildModel+":"+rel.RelationTypeName] = true
	}
	for _, want := range []string{
		"k8s_node->k8s_cluster:DEPLOYED_TO",
		"k8s_node->host:RUNS_ON",
		"service_instance->k8s_node:RUNS_ON",
		"k8s_workload->k8s_cluster:DEPLOYED_TO",
		"k8s_workload->service_instance:HAS_INSTANCE",
		"application_service->database:DEPENDS_ON",
		"application_service->cache:DEPENDS_ON",
		"application_service->message_queue:DEPENDS_ON",
		"database->platform:DEPLOYED_TO",
		"database->host:RUNS_ON",
		"database->database:REPLICATES_TO",
	} {
		if !pairs[want] {
			t.Fatalf("missing relation %s", want)
		}
	}
}

func TestStandardAIOpsModelsDeclareNameAndAlias(t *testing.T) {
	models := map[string]BuiltinModelSpec{}
	for _, spec := range append(append(HostPlatformBuiltinModels(), K8sBuiltinModels()...), DependencyBuiltinModels()...) {
		models[spec.Name] = spec
	}
	for _, model := range BuiltinStandardModels() {
		spec, ok := models[string(model)]
		if !ok {
			t.Fatalf("standard model %s has no built-in spec", model)
		}
		attrs := map[string]BuiltinAttributeSpec{}
		for _, attr := range spec.Attributes {
			attrs[attr.Name] = attr
		}
		for _, field := range []string{"uuid", "name", "alias"} {
			if _, ok := attrs[field]; !ok {
				t.Fatalf("standard model %s is missing %s", model, field)
			}
		}
		if !attrs["uuid"].Required || !attrs["uuid"].IsUnique || attrs["uuid"].Ownership != "system" {
			t.Fatalf("standard model %s uuid spec = %+v", model, attrs["uuid"])
		}
		if spec.UniqueKey == "" {
			t.Fatalf("standard model %s has no unique business key", model)
		}
	}
}

func TestServiceBuiltinModelsDeclareNameAndAlias(t *testing.T) {
	for _, spec := range ServiceBuiltinModels() {
		attrs := map[string]BuiltinAttributeSpec{}
		for _, attr := range spec.Attributes {
			attrs[attr.Name] = attr
		}
		for _, field := range []string{"name", "alias"} {
			if _, ok := attrs[field]; !ok {
				t.Fatalf("service model %s is missing %s", spec.Name, field)
			}
		}
	}
}
