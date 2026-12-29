package ci

import (
	"context"
	"errors"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

type semAttr struct {
	name string
	vt   string
}

func semSet(modelName string, attrs ...semAttr) *AttributeSet {
	specs := make(map[model.ID]AttributeSpec, len(attrs))
	byName := make(map[string]model.ID, len(attrs))
	for i, a := range attrs {
		id := model.ID(i + 1)
		specs[id] = AttributeSpec{ID: id, Name: a.name, ValueType: value.ValueType(a.vt)}
		byName[a.name] = id
	}
	return &AttributeSet{
		Type:    citypemodel.CIType{Base: model.Base{ID: 1}, Name: modelName},
		Specs:   specs,
		ByName:  byName,
		ByAlias: map[string]model.ID{},
	}
}

func semValues(set *AttributeSet, kv map[string]any) map[model.ID]any {
	out := make(map[model.ID]any, len(kv))
	for name, val := range kv {
		if id, ok := set.ByName[name]; ok {
			out[id] = val
		}
	}
	return out
}

func hostSemSet() *AttributeSet {
	return semSet("host",
		semAttr{AttrHostUUID, "2"}, semAttr{AttrHostKind, "2"}, semAttr{AttrTenancy, "2"},
		semAttr{AttrKindEvidenceSrc, "2"}, semAttr{AttrKindObservedAt, "3"}, semAttr{AttrKindConfidence, "1"},
		semAttr{"hypervisor_type", "2"}, semAttr{"cloud_provider", "2"}, semAttr{"cloud_account", "2"},
		semAttr{"region", "2"}, semAttr{"zone", "2"}, semAttr{"instance_id", "2"}, semAttr{"dedicated_host_id", "2"},
	)
}

func platformSemSet() *AttributeSet {
	return semSet("platform",
		semAttr{AttrPlatformCode, "2"}, semAttr{AttrPlatformType, "2"}, semAttr{AttrPlatformVendor, "2"},
		semAttr{"account", "2"}, semAttr{"region", "2"},
	)
}

func TestValidateHostSemanticsAcceptsVirtualMachineWithoutTenancy(t *testing.T) {
	set := hostSemSet()
	vm := semValues(set, map[string]any{AttrHostKind: "virtual_machine"})
	if err := ValidateEntitySemantics(set, vm, SemanticWriteCreate); err != nil {
		t.Fatalf("valid virtual_machine without tenancy rejected: %v", err)
	}
	vmHypervisor := semValues(set, map[string]any{AttrHostKind: "virtual_machine", "hypervisor_type": "vmware"})
	if err := ValidateEntitySemantics(set, vmHypervisor, SemanticWriteCreate); err != nil {
		t.Fatalf("valid virtual_machine with hypervisor_type rejected: %v", err)
	}
}

func TestValidateHostSemanticsKindAndTenancyMatrix(t *testing.T) {
	set := hostSemSet()
	validCloud := map[string]any{
		AttrHostKind: "cloud_instance", AttrTenancy: "shared",
		"cloud_provider": "aliyun", "cloud_account": "acc-1", "region": "cn-hangzhou", "instance_id": "i-1",
	}
	if err := ValidateEntitySemantics(set, semValues(set, validCloud), SemanticWriteCreate); err != nil {
		t.Fatalf("valid cloud_instance rejected: %v", err)
	}
	dedicated := map[string]any{
		AttrHostKind: "cloud_instance", AttrTenancy: "dedicated_host", "dedicated_host_id": "dh-1",
		"cloud_provider": "aliyun", "cloud_account": "acc-1", "region": "cn-hangzhou", "instance_id": "i-1",
	}
	if err := ValidateEntitySemantics(set, semValues(set, dedicated), SemanticWriteCreate); err != nil {
		t.Fatalf("valid dedicated_host cloud_instance rejected: %v", err)
	}

	cases := []struct {
		name string
		kv   map[string]any
	}{
		{"missing kind", map[string]any{}},
		{"unknown kind", map[string]any{AttrHostKind: "container"}},
		{"physical shared", map[string]any{AttrHostKind: "physical_server", AttrTenancy: "shared"}},
		{"vm with tenancy", map[string]any{AttrHostKind: "virtual_machine", AttrTenancy: "shared"}},
		{"cloud missing region", map[string]any{
			AttrHostKind: "cloud_instance", AttrTenancy: "shared",
			"cloud_provider": "aliyun", "cloud_account": "acc-1", "instance_id": "i-1",
		}},
		{"cloud dedicated without host id", map[string]any{
			AttrHostKind: "cloud_instance", AttrTenancy: "dedicated_host",
			"cloud_provider": "aliyun", "cloud_account": "acc-1", "region": "r", "instance_id": "i-1",
		}},
		{"cloud bare_metal", map[string]any{
			AttrHostKind: "cloud_instance", AttrTenancy: "bare_metal",
			"cloud_provider": "aliyun", "cloud_account": "acc-1", "region": "r", "instance_id": "i-1",
		}},
		{"hypervisor cloud", map[string]any{AttrHostKind: "virtual_machine", "hypervisor_type": "cloud"}},
		{"confidence out of range", map[string]any{AttrHostKind: "physical_server", AttrKindConfidence: 1.5}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateEntitySemantics(set, semValues(set, tc.kv), SemanticWriteCreate); !errors.Is(err, ErrHostSemantics) {
				t.Fatalf("error = %v, want ErrHostSemantics", err)
			}
		})
	}

	// A physical server with cloud provider evidence must declare bare_metal or
	// dedicated_host; it cannot be a plain shared physical server.
	physicalBareMetal := map[string]any{
		AttrHostKind: "physical_server", AttrTenancy: "bare_metal", "cloud_provider": "aliyun",
	}
	if err := ValidateEntitySemantics(set, semValues(set, physicalBareMetal), SemanticWriteCreate); err != nil {
		t.Fatalf("valid bare_metal physical_server rejected: %v", err)
	}
	physicalCloudWithoutTenancy := map[string]any{AttrHostKind: "physical_server", "cloud_provider": "aliyun"}
	if err := ValidateEntitySemantics(set, semValues(set, physicalCloudWithoutTenancy), SemanticWriteCreate); !errors.Is(err, ErrHostSemantics) {
		t.Fatalf("physical_server cloud field without tenancy error = %v", err)
	}
}

func TestValidatePlatformAndClusterSemantics(t *testing.T) {
	platform := platformSemSet()
	if err := ValidateEntitySemantics(platform, semValues(platform, map[string]any{
		AttrPlatformType: "public_cloud", "account": "acc-1", "region": "cn-hangzhou",
	}), SemanticWriteCreate); err != nil {
		t.Fatalf("valid public cloud platform rejected: %v", err)
	}
	if err := ValidateEntitySemantics(platform, semValues(platform, map[string]any{
		AttrPlatformType: "public_cloud", "account": "acc-1",
	}), SemanticWriteCreate); !errors.Is(err, ErrPlatformSemantics) {
		t.Fatalf("public cloud missing region error = %v", err)
	}
	if err := ValidateEntitySemantics(platform, semValues(platform, map[string]any{
		AttrPlatformType: "vmware",
	}), SemanticWriteCreate); !errors.Is(err, ErrPlatformSemantics) {
		t.Fatalf("unknown platform type error = %v", err)
	}

	cluster := semSet("cluster", semAttr{AttrClusterCode, "2"}, semAttr{AttrClusterType, "2"})
	if err := ValidateEntitySemantics(cluster, semValues(cluster, map[string]any{
		AttrClusterType: "kubernetes",
	}), SemanticWriteCreate); err != nil {
		t.Fatalf("valid cluster rejected: %v", err)
	}
	if err := ValidateEntitySemantics(cluster, semValues(cluster, map[string]any{
		AttrClusterType: "swarm",
	}), SemanticWriteCreate); !errors.Is(err, ErrClusterSemantics) {
		t.Fatalf("unknown cluster type error = %v", err)
	}
}

func TestValidateRelationSemanticsHostGraph(t *testing.T) {
	host := hostSemSet()
	platform := platformSemSet()
	rack := semSet("dcim_rack", semAttr{"rack_name", "2"})

	vm := semValues(host, map[string]any{AttrHostKind: "virtual_machine"})
	physical := semValues(host, map[string]any{AttrHostKind: "physical_server"})
	cloudShared := semValues(host, map[string]any{AttrHostKind: "cloud_instance", AttrTenancy: "shared"})
	cloudDedicated := semValues(host, map[string]any{AttrHostKind: "cloud_instance", AttrTenancy: "dedicated_host"})
	physicalBareMetal := semValues(host, map[string]any{AttrHostKind: "physical_server", AttrTenancy: "bare_metal"})
	vmEmpty := map[model.ID]any{}
	platformPublic := semValues(platform, map[string]any{AttrPlatformType: "public_cloud"})
	platformHCI := semValues(platform, map[string]any{AttrPlatformType: "hci"})

	if err := ValidateRelationSemantics("RUNS_ON", "host", "host", host, host, vm, physical); err != nil {
		t.Fatalf("vm -> physical rejected: %v", err)
	}
	if err := ValidateRelationSemantics("RUNS_ON", "host", "host", host, host, physical, vm); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("physical -> vm error = %v", err)
	}
	if err := ValidateRelationSemantics("RUNS_ON", "host", "host", host, host, cloudShared, physical); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("shared cloud -> physical error = %v", err)
	}
	if err := ValidateRelationSemantics("RUNS_ON", "host", "host", host, host, cloudDedicated, physical); err != nil {
		t.Fatalf("dedicated cloud -> physical rejected: %v", err)
	}
	if err := ValidateRelationSemantics("RUNS_ON", "host", "host", host, host, vmEmpty, physical); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("unclassified host source error = %v", err)
	}

	if err := ValidateRelationSemantics("DEPLOYED_TO", "host", "platform", host, platform, physicalBareMetal, platformPublic); err != nil {
		t.Fatalf("bare_metal -> public_cloud rejected: %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "host", "platform", host, platform, physical, platformPublic); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("plain physical -> public_cloud error = %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "host", "platform", host, platform, vm, platformPublic); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("vm -> public_cloud error = %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "host", "platform", host, platform, vm, platformHCI); err != nil {
		t.Fatalf("vm -> hci rejected: %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "host", "platform", host, platform, cloudShared, platformHCI); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("cloud -> hci error = %v", err)
	}

	if err := ValidateRelationSemantics("HAS_LOCATION", "dcim_rack", "host", rack, host, map[model.ID]any{}, vm); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("rack -> vm error = %v", err)
	}
	if err := ValidateRelationSemantics("HAS_LOCATION", "dcim_rack", "host", rack, host, map[model.ID]any{}, physical); err != nil {
		t.Fatalf("rack -> physical rejected: %v", err)
	}
}

// Integration: the ordinary write path rejects an invalid host create before
// touching the repository and rejects an update that merges to an invalid
// kind/tenancy combination using the stored host_kind.
type semanticWriteRepo struct {
	readRepoStub
	writeCalls  int
	upsertCalls int
	ci          *cimodel.CI
	rows        []ValueRow
}

func (r *semanticWriteRepo) LoadCI(context.Context, model.ID) (*cimodel.CI, error) {
	return r.ci, nil
}
func (r *semanticWriteRepo) ValueRowsForCIs(context.Context, []model.ID) (map[model.ID][]ValueRow, error) {
	out := map[model.ID][]ValueRow{}
	if r.ci != nil {
		out[r.ci.ID] = r.rows
	}
	return out, nil
}
func (r *semanticWriteRepo) WriteCI(context.Context, WriteSpec) (*WriteResult, error) {
	r.writeCalls++
	return &WriteResult{CIID: 7, Created: true}, nil
}
func (r *semanticWriteRepo) UpsertCIValues(context.Context, UpdateInput) ([]Change, error) {
	r.upsertCalls++
	return nil, nil
}

type semanticHostResolver struct {
	host *AttributeSet
}

func (r semanticHostResolver) ResolveForCI(_ context.Context, ref string) (*AttributeSet, error) {
	if ref == "host" || ref == "1" {
		return r.host, nil
	}
	return nil, nil
}
func (r semanticHostResolver) RelationBetween(context.Context, model.ID, model.ID) (TypeRelationRule, bool, error) {
	return TypeRelationRule{}, false, nil
}
func (r semanticHostResolver) HierarchyLevels(context.Context, model.ID, int, bool) (HierarchyLevels, error) {
	return HierarchyLevels{}, nil
}

func semanticHostSetWithOwnership() *AttributeSet {
	set := hostSemSet()
	// The resolver contract for ordinary writes expects curated attributes.
	for id, spec := range set.Specs {
		spec.Ownership = citypemodel.OwnershipCurated
		set.Specs[id] = spec
	}
	return set
}

func TestCreateRejectsInvalidHostSemanticsBeforeRepository(t *testing.T) {
	set := semanticHostSetWithOwnership()
	repo := &semanticWriteRepo{}
	uc := NewUsecase(repo, semanticHostResolver{host: set}, nil)
	_, err := uc.Create(context.Background(), WriteRequest{
		TypeRef: "host",
		Values: map[string]any{
			"host_uuid": "h-1", "host_kind": "cloud_instance", "tenancy": "shared",
			"cloud_provider": "aliyun", "cloud_account": "acc-1", "instance_id": "i-1",
			// region deliberately missing
		},
	})
	if !errors.Is(err, ErrHostSemantics) {
		t.Fatalf("Create() error = %v, want ErrHostSemantics", err)
	}
	if repo.writeCalls != 0 {
		t.Fatalf("WriteCI calls = %d, want 0", repo.writeCalls)
	}
}

func TestUpdateMergesStoredHostKindForSemanticValidation(t *testing.T) {
	set := semanticHostSetWithOwnership()
	kindID := set.ByName[AttrHostKind]
	repo := &semanticWriteRepo{
		ci:   &cimodel.CI{Base: model.Base{ID: 42}, TypeID: 1},
		rows: []ValueRow{{AttrID: kindID, Table: value.TableIndexTexts, Text: "physical_server"}},
	}
	uc := NewUsecase(repo, semanticHostResolver{host: set}, nil)
	_, err := uc.Update(context.Background(), 42, WriteRequest{
		Values: map[string]any{"tenancy": "shared"},
	})
	if !errors.Is(err, ErrHostSemantics) {
		t.Fatalf("Update() error = %v, want ErrHostSemantics", err)
	}
	if repo.upsertCalls != 0 {
		t.Fatalf("UpsertCIValues calls = %d, want 0", repo.upsertCalls)
	}

	// A valid tenancy update on the stored physical server still writes.
	_, err = uc.Update(context.Background(), 42, WriteRequest{
		Values: map[string]any{"tenancy": "bare_metal", "cloud_provider": "aliyun"},
	})
	if err != nil {
		t.Fatalf("valid Update() error = %v", err)
	}
	if repo.upsertCalls != 1 {
		t.Fatalf("UpsertCIValues calls = %d, want 1", repo.upsertCalls)
	}
}

type semanticRelationRepo struct {
	readRepoStub
	cis           map[model.ID]*cimodel.CI
	values        map[model.ID][]ValueRow
	relationTypes map[model.ID]citypemodel.RelationType
	added         int
	last          RelationAddSpec
}

func (r *semanticRelationRepo) RelationTypesByID(_ context.Context, ids []model.ID) (map[model.ID]citypemodel.RelationType, error) {
	out := map[model.ID]citypemodel.RelationType{}
	for _, id := range ids {
		if rt, ok := r.relationTypes[id]; ok {
			out[id] = rt
		}
	}
	return out, nil
}

func (r *semanticRelationRepo) LoadCI(_ context.Context, id model.ID) (*cimodel.CI, error) {
	return r.cis[id], nil
}
func (r *semanticRelationRepo) ValueRowsForCIs(_ context.Context, ids []model.ID) (map[model.ID][]ValueRow, error) {
	out := map[model.ID][]ValueRow{}
	for _, id := range ids {
		if rows, ok := r.values[id]; ok {
			out[id] = rows
		}
	}
	return out, nil
}
func (r *semanticRelationRepo) AddRelation(_ context.Context, in RelationAddSpec) (*cimodel.Relation, error) {
	r.added++
	r.last = in
	return &cimodel.Relation{Base: model.Base{ID: 1}, FirstCIID: in.FirstCIID, SecondCIID: in.SecondCIID, RelationTypeID: in.RelationTypeID}, nil
}

type semanticRelationResolver struct {
	set  *AttributeSet
	rule TypeRelationRule
}

func (r semanticRelationResolver) ResolveForCI(_ context.Context, ref string) (*AttributeSet, error) {
	if ref == "host" || ref == "1" {
		return r.set, nil
	}
	return nil, nil
}
func (r semanticRelationResolver) RelationBetween(context.Context, model.ID, model.ID) (TypeRelationRule, bool, error) {
	return r.rule, true, nil
}
func (r semanticRelationResolver) HierarchyLevels(context.Context, model.ID, int, bool) (HierarchyLevels, error) {
	return HierarchyLevels{}, nil
}

func TestAddRelationRejectsInvalidHostSemanticsBeforeWrite(t *testing.T) {
	set := hostSemSet()
	for id, spec := range set.Specs {
		spec.Ownership = citypemodel.OwnershipCurated
		set.Specs[id] = spec
	}
	kindID := set.ByName[AttrHostKind]
	repo := &semanticRelationRepo{
		cis: map[model.ID]*cimodel.CI{
			100: {Base: model.Base{ID: 100}, TypeID: 1},
			101: {Base: model.Base{ID: 101}, TypeID: 1},
		},
		values: map[model.ID][]ValueRow{
			100: {{AttrID: kindID, Table: value.TableIndexTexts, Text: "virtual_machine"}},
			101: {{AttrID: kindID, Table: value.TableIndexTexts, Text: "physical_server"}},
		},
	}
	uc := NewUsecase(repo, semanticRelationResolver{
		set:  set,
		rule: TypeRelationRule{RelationTypeID: 10, Constraint: model.ConstraintMany2Many, RelationTypeName: "RUNS_ON"},
	}, nil)
	repo.relationTypes = map[model.ID]citypemodel.RelationType{
		10: {Name: "RUNS_ON"},
		20: {Name: "DEPLOYED_TO"},
	}

	// An explicit relation type cannot select a weaker rule to bypass the pair
	// rule (RUNS_ON here).
	if _, err := uc.AddRelation(context.Background(), AddRelationRequest{FirstCIID: 100, SecondCIID: 101, RelationTypeID: 20}, AuditInfo{Actor: 7}); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("AddRelation semantic type override error = %v, want ErrRelationSemantics", err)
	}
	if repo.added != 0 {
		t.Fatalf("AddRelation wrote %d edges on override, want 0", repo.added)
	}

	// physical_server -> virtual_machine is the wrong RUNS_ON direction.
	if _, err := uc.AddRelation(context.Background(), AddRelationRequest{FirstCIID: 101, SecondCIID: 100}, AuditInfo{Actor: 7}); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("AddRelation wrong direction error = %v, want ErrRelationSemantics", err)
	}
	if repo.added != 0 {
		t.Fatalf("AddRelation wrote %d edges, want 0", repo.added)
	}

	if _, err := uc.AddRelation(context.Background(), AddRelationRequest{FirstCIID: 100, SecondCIID: 101}, AuditInfo{Actor: 7}); err != nil {
		t.Fatalf("AddRelation valid direction error = %v", err)
	}
	if repo.added != 1 {
		t.Fatalf("AddRelation wrote %d edges, want 1", repo.added)
	}
}

func TestWriteWithRelationsValidatesEdgeSemantics(t *testing.T) {
	set := semanticHostSetWithOwnership()
	kindID := set.ByName[AttrHostKind]
	repo := &semanticRelationRepo{
		cis: map[model.ID]*cimodel.CI{
			101: {Base: model.Base{ID: 101}, TypeID: 1},
		},
		values: map[model.ID][]ValueRow{
			101: {{AttrID: kindID, Table: value.TableIndexTexts, Text: "physical_server"}},
		},
		relationTypes: map[model.ID]citypemodel.RelationType{10: {Name: "RUNS_ON"}},
	}
	uc := NewUsecase(repo, semanticRelationResolver{
		set:  set,
		rule: TypeRelationRule{RelationTypeID: 10, Constraint: model.ConstraintMany2Many, RelationTypeName: "RUNS_ON"},
	}, nil)

	// A shared cloud instance must not be written with RUNS_ON to a physical host.
	_, err := uc.WriteWithRelations(context.Background(), WriteRequest{
		TypeRef: "host",
		Values: map[string]any{
			"host_uuid": "h-cloud", "host_kind": "cloud_instance", "tenancy": "shared",
			"cloud_provider": "aliyun", "cloud_account": "acc-1", "region": "cn-hangzhou", "instance_id": "i-1",
		},
	}, []RelationSpec{{
		PeerCIID: 101, PeerTypeID: 1, DiscoveredIsFirst: true, DiscoveredTypeID: 1,
		RelationTypeID: 10, Constraint: model.ConstraintMany2Many,
	}}, false)
	if !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("WriteWithRelations error = %v, want ErrRelationSemantics", err)
	}
}

func TestValidateK8sAndDependencyRelationSemantics(t *testing.T) {
	k8sNode := semSet("k8s_node", semAttr{AttrNodeUID, "2"})
	k8sCluster := semSet("k8s_cluster", semAttr{"cluster_uid", "2"})
	cluster := semSet("cluster", semAttr{AttrClusterCode, "2"}, semAttr{AttrClusterType, "2"})
	db := semSet("database", semAttr{AttrDatabaseCode, "2"})
	platform := platformSemSet()
	kube := semValues(cluster, map[string]any{AttrClusterType: "kubernetes"})
	vmCluster := semValues(cluster, map[string]any{AttrClusterType: "virtualization"})
	if err := ValidateRelationSemantics("DEPLOYED_TO", "k8s_node", "k8s_cluster", k8sNode, k8sCluster, map[model.ID]any{}, map[model.ID]any{}); err != nil {
		t.Fatalf("k8s_node -> k8s_cluster rejected: %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "k8s_workload", "k8s_cluster", semSet("k8s_workload", semAttr{AttrWorkloadUID, "2"}), k8sCluster, map[model.ID]any{}, map[model.ID]any{}); err != nil {
		t.Fatalf("k8s_workload -> k8s_cluster rejected: %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "k8s_node", "cluster", k8sNode, cluster, map[model.ID]any{}, kube); err != nil {
		t.Fatalf("legacy k8s_node -> kubernetes cluster rejected: %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "k8s_node", "cluster", k8sNode, cluster, map[model.ID]any{}, vmCluster); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("k8s_node -> VM cluster error = %v", err)
	}
	platformPublic := semValues(platform, map[string]any{AttrPlatformType: "public_cloud"})
	if err := ValidateRelationSemantics("DEPLOYED_TO", "database", "platform", db, platform, map[model.ID]any{}, platformPublic); err != nil {
		t.Fatalf("database -> public cloud rejected: %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "database", "platform", db, platform, map[model.ID]any{}, semValues(platform, map[string]any{AttrPlatformType: "bad"})); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("database -> bad platform error = %v", err)
	}
	cacheCluster := semSet("cache_mw_cluster", semAttr{"uuid", "2"})
	if err := ValidateRelationSemantics("DEPLOYED_TO", "cache_mw_cluster", "platform", cacheCluster, platform, map[model.ID]any{}, platformPublic); err != nil {
		t.Fatalf("cache cluster -> public cloud rejected: %v", err)
	}
	if err := ValidateRelationSemantics("DEPLOYED_TO", "cache_mw_cluster", "platform", cacheCluster, platform, map[model.ID]any{}, semValues(platform, map[string]any{AttrPlatformType: "bad"})); !errors.Is(err, ErrRelationSemantics) {
		t.Fatalf("cache cluster -> bad platform error = %v", err)
	}
}

func TestAIOpsCatalogSemantics(t *testing.T) {
	for _, tc := range []struct {
		model, field   string
		valid, invalid int
	}{
		{"service_endpoint", "listen_port", 65535, 65536},
		{"deployment_group", "min_ready", 0, -1},
		{"monitor_target", "refresh_seconds", 30, 0},
		{"message_topic", "partition_count", 1, -1},
		{"slo", "window_seconds", 60, 0},
	} {
		set := semSet(tc.model, semAttr{tc.field, "0"})
		for _, v := range []int{tc.valid, tc.invalid} {
			values := semValues(set, map[string]any{tc.field: v})
			err := (&Usecase{}).validateEntityWrite(context.Background(), set, 0, values, SemanticWriteCreate)
			if (err == nil) != (v == tc.valid) {
				t.Errorf("%s = %d: %v", tc.field, v, err)
			}
		}
	}
	host := hostSemSet()
	for _, kind := range []string{"virtual_machine", "cloud_instance", "physical_server", ""} {
		err := ValidateRelationSemantics("POWERED_BY", "host", "pdu", host, nil, semValues(host, map[string]any{AttrHostKind: kind}), nil)
		if (err == nil) != (kind == "physical_server") {
			t.Errorf("power for %q: %v", kind, err)
		}
	}
}

func TestAddRelationCarriesObservationEvidence(t *testing.T) {
	set := hostSemSet()
	for id, spec := range set.Specs {
		spec.Ownership = citypemodel.OwnershipCurated
		set.Specs[id] = spec
	}
	kindID := set.ByName[AttrHostKind]
	repo := &semanticRelationRepo{
		cis: map[model.ID]*cimodel.CI{
			100: {Base: model.Base{ID: 100}, TypeID: 1},
			101: {Base: model.Base{ID: 101}, TypeID: 1},
		},
		values: map[model.ID][]ValueRow{
			100: {{AttrID: kindID, Table: value.TableIndexTexts, Text: "virtual_machine"}},
			101: {{AttrID: kindID, Table: value.TableIndexTexts, Text: "physical_server"}},
		},
		relationTypes: map[model.ID]citypemodel.RelationType{10: {Name: "RUNS_ON"}},
	}
	uc := NewUsecase(repo, semanticRelationResolver{
		set:  set,
		rule: TypeRelationRule{RelationTypeID: 10, Constraint: model.ConstraintMany2Many, RelationTypeName: "RUNS_ON"},
	}, nil)
	observed := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	confidence := 0.75
	if _, err := uc.AddRelation(context.Background(), AddRelationRequest{
		FirstCIID: 100, SecondCIID: 101,
		EvidenceSource: "import", ObservedAt: &observed, Confidence: &confidence,
	}, AuditInfo{}); err != nil {
		t.Fatalf("AddRelation: %v", err)
	}
	if repo.last.ObservedAt == nil || !repo.last.ObservedAt.Equal(observed) ||
		repo.last.Confidence == nil || *repo.last.Confidence != confidence ||
		repo.last.EvidenceSource != "import" {
		t.Fatalf("relation spec lost evidence: %+v", repo.last)
	}
}
