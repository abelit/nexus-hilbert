package ci

import (
	"context"
	"fmt"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// The BUILT-IN MODELS: the models a product feature addresses by a fixed name.
//
// DCIM and IPAM are not separate table families — they are ordinary CI models
// with reserved names, and cantor resolved them the same way
// (`CITypeCache.get(BuiltinModelEnum.DCIM_RACK)`). Everything about them is
// still EAV: their attributes live in c_attributes, their instances in c_cis.
// What is fixed is the NAME, and therefore the name is what this port resolves.
//
// NOTHING CREATES THEM. There is no code in cantor that seeds `dcim_rack` or
// `ipam_subnet`; a deployment either has them or the feature answers 404. That
// matters more here than there, because a fresh install of this port has no way
// to know the names at all — see EnsureBuiltinModels, which exists for exactly
// that reason and does nothing on a database that already has them.
type BuiltinModel string

const (
	// ModelDCIMRegion is the top of the data-centre tree.
	ModelDCIMRegion BuiltinModel = "dcim_region"

	// ModelDCIMIDC is a data centre, under a region.
	ModelDCIMIDC BuiltinModel = "dcim_idc"

	// ModelDCIMServerRoom is a room, under a data centre.
	ModelDCIMServerRoom BuiltinModel = "dcim_server_room"

	// ModelDCIMRack is a rack, under a room.
	ModelDCIMRack BuiltinModel = "dcim_rack"

	// ModelIPAMScope is a grouping of subnets that is not itself an address
	// range. cantor's scopes are the IPAM tree's inner nodes.
	ModelIPAMScope BuiltinModel = "ipam_scope"

	// ModelIPAMSubnet is a CIDR range.
	ModelIPAMSubnet BuiltinModel = "ipam_subnet"

	// ModelIPAMAddress is one address inside a subnet.
	ModelIPAMAddress BuiltinModel = "ipam_address"

	// ModelBusinessService is the business-service layer: the node AIOps rolls
	// impact up to. It is a template model, not a cantor-resolved one.
	ModelBusinessService BuiltinModel = "business_service"

	// ModelApplicationService is the deployable application/microservice layer:
	// the call graph's node.
	ModelApplicationService BuiltinModel = "application_service"

	// ModelServiceInstance is the runtime instance layer (Pod/process/container).
	ModelServiceInstance BuiltinModel = "service_instance"

	// ModelHost is the unified compute-host model: physical servers, virtual
	// machines and cloud instances share one canonical identity model.
	ModelHost BuiltinModel = "host"

	// ModelPlatform is the shared platform/management-domain model.
	ModelPlatform BuiltinModel = "platform"

	// ModelCluster is the cluster/failure-domain model between a platform and
	// its members.
	ModelCluster BuiltinModel = "cluster"

	// ModelK8sCluster is the Kubernetes cluster/failure-domain model. K8s
	// nodes and workloads point to it through DEPLOYED_TO.
	ModelK8sCluster BuiltinModel = "k8s_cluster"

	// ModelK8sNode is a Kubernetes worker/control-plane node. It stays a
	// separate CI and links to its actual host through RUNS_ON.
	ModelK8sNode BuiltinModel = "k8s_node"

	// ModelK8sWorkload is an optional stable workload object (Deployment,
	// StatefulSet, DaemonSet, Job, CronJob) between a cluster and Pods.
	ModelK8sWorkload BuiltinModel = "k8s_workload"

	ModelDatabase     BuiltinModel = "database"
	ModelCache        BuiltinModel = "cache"
	ModelMessageQueue BuiltinModel = "message_queue"
)

// The AIOps host/platform attribute names driven by validation and AIOps
// queries. Other attributes on these models are ordinary names resolved from
// the model's effective attribute set.
const (
	AttrHostUUID        = "host_uuid"
	AttrHostKind        = "host_kind"
	AttrTenancy         = "tenancy"
	AttrKindEvidenceSrc = "kind_evidence_source"
	AttrKindObservedAt  = "kind_observed_at"
	AttrKindConfidence  = "kind_confidence"
	AttrHypervisorType  = "hypervisor_type"
	AttrPlatformCode    = "platform_code"
	AttrPlatformType    = "platform_type"
	AttrPlatformVendor  = "platform_vendor"
	AttrClusterCode     = "cluster_code"
	AttrClusterType     = "cluster_type"
	AttrNodeUID         = "node_uid"
	AttrWorkloadUID     = "workload_uid"
	// BuiltinOwnerReferenceModel is the existing member dictionary model that
	// production `owner` attributes reference. Fresh deployments without that
	// model keep the text fallback declared by the service/governance specs.
	BuiltinOwnerReferenceModel = "members"
	AttrDatabaseCode           = "database_code"
	AttrCacheCode              = "cache_code"
	AttrMQCode                 = "mq_code"
)

// The built-in RACK attributes, by name.
//
// `u_count` is the rack's height in units and `free_u_count` the capacity its
// contents leave; `u_start` and `u_count` are also read from a DEVICE, where
// they say which units it occupies. cantor read all four by these names off the
// model's attribute set, so a rack model that spells them differently is a
// model the feature cannot drive.
const (
	// AttrUnitCount is a rack's height in units, or a device's height.
	AttrUnitCount = "u_count"

	// AttrUnitStart is the lowest unit an instance occupies, counting from 1.
	AttrUnitStart = "u_start"

	// AttrFreeUnitCount is a rack's remaining capacity, maintained by the
	// placement operations.
	AttrFreeUnitCount = "free_u_count"

	// AttrUnitSlotAbnormal marks a rack whose devices overlap.
	AttrUnitSlotAbnormal = "u_slot_abnormal"
)

// The built-in IPAM attributes, by name.
//
// THE SUBNET'S FOUR NUMBERS ARE MAINTAINED, not read from the addresses on
// every request: `hosts_count` is a function of the CIDR alone, while
// `assign_count`, `used_count` and `free_count` are recomputed whenever an
// address changes. cantor kept them the same way, and its `free_count` is what
// the IPAM page's usage bar draws.
const (
	// AttrCIDR is a subnet's range in CIDR notation.
	AttrCIDR = "cidr"

	// AttrIP is an address's dotted quad.
	AttrIP = "ip"

	// AttrAssignStatus is an address's state: see AddressStatus.
	AttrAssignStatus = "assign_status"

	// AttrIsUsed says whether an address is observed in use, which is not the
	// same question as whether it is assigned.
	AttrIsUsed = "is_used"

	// AttrHostsCount is how many hosts a subnet's range holds.
	AttrHostsCount = "hosts_count"

	// AttrAssignCount is how many of a subnet's addresses are assigned or
	// reserved.
	AttrAssignCount = "assign_count"

	// AttrUsedCount is how many are assigned or reserved AND observed in use.
	AttrUsedCount = "used_count"

	// AttrFreeCount is the capacity the addresses leave.
	AttrFreeCount = "free_count"

	// The address and subnet annotations cantor's dialogs edit. They are
	// ordinary attributes: a deployment that does not declare them simply gets
	// a dialog with fewer fields, because the write path drops unknown keys.
	AttrDescription       = "description"
	AttrGateway           = "gateway"
	AttrSubnetMask        = "subnet_mask"
	AttrMACAddress        = "mac_address"
	AttrUsage             = "usage"
	AttrUseObj            = "use_obj"
	AttrOperationalStatus = "operational_status"
	AttrVLANID            = "vlan_id"
	AttrVRF               = "vrf"
	AttrSubnetUsage       = "subnet_usage"
	AttrComments          = "comments"
	AttrIPRangeStart      = "ip_range_start"
	AttrIPRangeEnd        = "ip_range_end"
)

// AddressStatus is an address's assignment state.
//
// THE VALUES ARE CANTOR'S NUMBERS and they are stored as numbers, so a client
// that sends `assign_status=0` and one that sends the wire form of this type
// mean the same thing.
type AddressStatus int32

const (
	// AddressAssigned is an address given to something.
	AddressAssigned AddressStatus = 0

	// AddressUnassigned is an address explicitly given back. It is a STATE, not
	// the absence of one: cantor kept the row and the value.
	AddressUnassigned AddressStatus = 1

	// AddressReserved is an address held back from automatic use.
	AddressReserved AddressStatus = 2
)

// Valid reports whether a stored number is one of the three states.
func (s AddressStatus) Valid() bool {
	return s == AddressAssigned || s == AddressUnassigned || s == AddressReserved
}

// DefaultDeviceUnits is the height assumed for a device that declares none.
//
// IT IS CANTOR'S NUMBER, and the reason a device without one still occupies
// space: a model that does not describe its own height would otherwise be
// summed as zero, and a rack of them would report every unit free.
const DefaultDeviceUnits int32 = 2

// Builtin models and attributes that a feature cannot run without.
var (
	// ErrBuiltinModelMissing is returned when a feature's model is not in
	// c_ci_types. cantor answered 404 with the model's name; the port says the
	// same thing and adds what to do about it, because on a fresh install the
	// reader has never heard of the name either.
	ErrBuiltinModelMissing = fmt.Errorf("%w: a built-in model this feature needs is not configured", errs.ErrNotFound)

	// ErrBuiltinAttributeMissing is returned when a built-in model exists but
	// does not carry an attribute the feature drives.
	//
	// A MISSING ATTRIBUTE IS NOT A SOFT FAILURE. cantor read the attribute out
	// of a dict and let the absence become a zero: a rack with no `u_count`
	// reported ZERO free units for every operation, which reads as "full" and
	// is indistinguishable from a rack that really is full. A model the feature
	// cannot express is worth saying so about.
	ErrBuiltinAttributeMissing = fmt.Errorf("%w: a built-in model is missing an attribute this feature drives", errs.ErrInvalid)
)

// BuiltinTypes resolves the models a feature addresses by name.
//
// One lookup per name per call, and the caller holds the result for the
// operation: a rack mutation resolves the rack's model once, not once per
// device.
type BuiltinTypes struct {
	byName map[BuiltinModel]*AttributeSet
}

// ResolveBuiltin resolves each named model and returns a set that can be asked
// for them.
func (u *Usecase) ResolveBuiltin(ctx context.Context, names ...BuiltinModel) (*BuiltinTypes, error) {
	if u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	out := &BuiltinTypes{byName: make(map[BuiltinModel]*AttributeSet, len(names))}
	for _, name := range names {
		if _, done := out.byName[name]; done {
			continue
		}
		set, err := u.types.ResolveForCI(ctx, string(name))
		if err != nil {
			return nil, err
		}
		if set == nil {
			return nil, fmt.Errorf("%w: %s", ErrBuiltinModelMissing, name)
		}
		out.byName[name] = set
	}
	return out, nil
}

// Get returns a resolved model.
func (b *BuiltinTypes) Get(name BuiltinModel) (*AttributeSet, bool) {
	set, ok := b.byName[name]
	return set, ok
}

// AttrID resolves one of a model's attributes by name.
//
// The name is resolved through the model's EFFECTIVE set rather than read off a
// column, so an attribute inherited from a parent model counts — which is how a
// deployment that factors the built-in attributes into a shared parent model
// still works.
func (b *BuiltinTypes) AttrID(name BuiltinModel, attr string) (model.ID, bool) {
	set, ok := b.byName[name]
	if !ok {
		return 0, false
	}
	id, ok := set.ByName[attr]
	return id, ok
}

// RequireAttr resolves an attribute the feature cannot run without.
func (b *BuiltinTypes) RequireAttr(name BuiltinModel, attr string) (model.ID, error) {
	id, ok := b.AttrID(name, attr)
	if !ok {
		return 0, fmt.Errorf("%w: %s.%s", ErrBuiltinAttributeMissing, name, attr)
	}
	return id, nil
}

// AttrIDOr resolves an attribute that may legitimately be absent.
func (b *BuiltinTypes) AttrIDOr(name BuiltinModel, attr string) model.ID {
	id, _ := b.AttrID(name, attr)
	return id
}

// --- the tree ---

// DCIMLevel is one level of the data-centre tree, outermost first.
//
// THE ORDER IS THE CONTAINMENT ORDER and each level's model is the next one's
// parent. It is a package-level value rather than a parameter because every
// endpoint that walks the tree walks this one.
var DCIMLevels = []BuiltinModel{
	ModelDCIMRegion,
	ModelDCIMIDC,
	ModelDCIMServerRoom,
}

// DCIMRackLevel is the level below the tree: a rack belongs to a room but is
// not part of the tree's own nesting, which stops at rooms.
const DCIMRackParent = ModelDCIMServerRoom

// DCIMNodeTypes are the models a node's create/update/delete addresses, keyed
// by the short name the console puts in the URL.
//
// THE SHORT NAME IS AN INPUT THE CALLER CHOOSES, so it is a closed map rather
// than a string the port passes through: `/dcim/{type}` with an arbitrary type
// would otherwise let a caller create any model's instance through the DCIM
// tree's endpoints.
var DCIMNodeTypes = map[string]BuiltinModel{
	"region":      ModelDCIMRegion,
	"idc":         ModelDCIMIDC,
	"server_room": ModelDCIMServerRoom,
	"rack":        ModelDCIMRack,
}

// DCIMNodeType resolves the console's short type name.
func DCIMNodeType(short string) (BuiltinModel, bool) {
	name, ok := DCIMNodeTypes[short]
	return name, ok
}

// DCIMParentOf is the model a level's nodes hang under, and whether there is
// one. A region is a root.
func DCIMParentOf(name BuiltinModel) (BuiltinModel, bool) {
	for i, level := range DCIMLevels {
		if level == name {
			if i == 0 {
				return "", false
			}
			return DCIMLevels[i-1], true
		}
	}
	if name == ModelDCIMRack {
		return DCIMRackParent, true
	}
	return "", false
}

// --- what a built-in model has to look like ---

// BuiltinAttributeSpec is one attribute a built-in model needs.
type BuiltinAttributeSpec struct {
	Name string

	// Alias is the display label when the dictionary entry is created. Empty
	// falls back to Name so existing specs keep their historical label.
	Alias string

	// ValueType is a value package code ("0" integer, "1" float, "2" text,
	// "3" datetime, "7" boolean). It travels as the code rather than as the
	// type because the model configuration module takes the code, and a
	// translation here would be one more place the two could disagree.
	ValueType string

	IsIndex  bool
	IsUnique bool
	IsList   bool

	// Required marks the binding as required for creates. Existing bindings
	// are never modified: this only shapes a binding the bootstrap creates.
	Required bool

	// Ownership is the RFC-012 binding ownership policy. Empty leaves the
	// binding default (curated); a non-empty value is applied only to bindings
	// this bootstrap creates.
	Ownership string

	// Choices, when non-empty, create a static choice attribute whose stored
	// values are the listed Values. Labels are display text only.
	Choices []BuiltinChoice

	// ReferenceTypeName, when non-empty, marks this attribute as compatible
	// with an existing reference attribute pointing at the named model. The
	// production `owner` dictionary attribute is an integer reference to
	// `members`; fresh deployments without that model use ValueType instead.
	ReferenceTypeName string

	// LegacyNonUnique accepts an existing shared attribute whose unique bit
	// was never set in an adopted deployment (for example the shared `ip`
	// dictionary entry). Fresh attributes are still created unique.
	LegacyNonUnique bool

	// LegacyOwnerships accepts existing binding ownership policies on legacy
	// deployments. Fresh bindings still use Ownership.
	LegacyOwnerships []string
}

// BuiltinChoice is one static choice of a built-in attribute.
type BuiltinChoice struct {
	Value string
	Label string
}

// BuiltinRelationSpec is one model relation a built-in feature needs.
//
// THE FEATURE DECLARES ITS OWN SHAPE for the same reason BuiltinModelSpec does:
// the model configuration module creates it without knowing which feature
// consumes it. The bootstrap skips a pair that already has a live rule, so an
// operator's cardinality or relation-type choice is never overwritten.
type BuiltinRelationSpec struct {
	ParentModel string
	ChildModel  string

	// RelationTypeName is the vocabulary the pair uses. It must be one of the
	// managed target relation types (see TargetRelationType); the bootstrap
	// creates the word with its shared semantics when the dictionary does not
	// have it yet.
	RelationTypeName string

	Constraint model.Constraint

	// LegacyConstraints accepts adopted relation cardinalities that differ
	// from the contract while existing data is preserved.
	LegacyConstraints []model.Constraint

	// AllowSelf is true only for a structural self-hierarchy, currently
	// ipam_subnet -> ipam_subnet.
	AllowSelf bool
}

// The managed target vocabulary the built-ins use. These are the same words
// the relation split migrates to, so a bootstrapped database and a migrated
// one speak the same language.
const (
	// BuiltinLocationRelation is the structural position word for the DCIM
	// tree: region contains IDC contains room contains rack.
	BuiltinLocationRelation = "HAS_LOCATION"

	// BuiltinPartOfRelation is the structural composition word for the IPAM
	// scope -> subnet and nested subnet hierarchy.
	BuiltinPartOfRelation = "CONTAINS"

	// BuiltinAllocatedRelation is the address-allocation word for subnet ->
	// address.
	BuiltinAllocatedRelation = "ALLOCATES"

	// BuiltinHasInstanceRelation is the application-service -> service-instance
	// word. CMDB stores type -> instance; the topocortex target is INSTANCE_OF,
	// so the type declares inverse_of.
	BuiltinHasInstanceRelation = "HAS_INSTANCE"

	// BuiltinCallsRelation is the synchronous caller -> callee word. The model
	// pair is application_service -> application_service, a legitimate
	// many-to-many self-pair.
	BuiltinCallsRelation = "CALLS"

	// BuiltinRunsOnRelation is the runtime-host word: a VM/cloud host/service
	// instance runs on a physical host.
	BuiltinRunsOnRelation = "RUNS_ON"

	// BuiltinDeployedToRelation is the deployment/failure-domain word.
	BuiltinDeployedToRelation = "DEPLOYED_TO"

	// BuiltinHasMemberRelation is the structural membership word.
	BuiltinHasMemberRelation = "HAS_MEMBER"
)

// DCIMBuiltinRelations is the fixed data-centre tree. The rack -> device edge is
// deliberately absent: which models are devices is the deployment's decision.
// CommonModelFieldAttributes returns the four standard fields every CMDB
// model exposes: ID (uuid), code, name and alias. The dictionary entries are
// shared; the model migration and new-model paths bind them to every model.
func CommonModelFieldAttributes() []BuiltinAttributeSpec {
	return []BuiltinAttributeSpec{
		{Name: "uuid", Alias: "ID", ValueType: builtinTextType, IsIndex: true, IsUnique: true},
		{Name: "code", Alias: "代码", ValueType: builtinTextType, IsIndex: true, IsUnique: true},
		{Name: "name", Alias: "名称", ValueType: builtinTextType, IsIndex: true},
		{Name: "alias", Alias: "别名", ValueType: builtinTextType, IsIndex: true},
	}
}

// BuiltinStandardModels are the newly introduced AIOps models that share the
// standard uuid/name/alias fields. `uuid` follows the vserver ID field and is
// the immutable UUID-style identifier; the model-specific contract key remains
// available for domain lookups.
func BuiltinStandardModels() []BuiltinModel {
	return []BuiltinModel{
		ModelHost, ModelPlatform, ModelCluster,
		ModelK8sCluster, ModelK8sNode, ModelK8sWorkload,
		ModelDatabase, ModelCache, ModelMessageQueue,
	}
}

// BuiltinAliasModels are the new built-in models that also carry the standard
// display alias field (the three RFC-011 service-layer models included).
func BuiltinAliasModels() []BuiltinModel {
	return append(BuiltinStandardModels(),
		ModelBusinessService, ModelApplicationService, ModelServiceInstance)
}

func standardModelFields() []BuiltinAttributeSpec {
	return []BuiltinAttributeSpec{
		{Name: "uuid", ValueType: builtinTextType, IsIndex: true, IsUnique: true, Required: true, Ownership: "system", LegacyOwnerships: []string{"curated"}},
		{Name: "alias", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
	}
}

func DCIMBuiltinRelations() []BuiltinRelationSpec {
	return []BuiltinRelationSpec{
		{ParentModel: string(ModelDCIMRegion), ChildModel: string(ModelDCIMIDC), RelationTypeName: BuiltinLocationRelation, Constraint: model.ConstraintOne2Many},
		{ParentModel: string(ModelDCIMIDC), ChildModel: string(ModelDCIMServerRoom), RelationTypeName: BuiltinLocationRelation, Constraint: model.ConstraintOne2Many},
		{ParentModel: string(ModelDCIMServerRoom), ChildModel: string(ModelDCIMRack), RelationTypeName: BuiltinLocationRelation, Constraint: model.ConstraintOne2Many},
	}
}

// IPAMBuiltinRelations is the scope -> subnet -> address tree, plus the nested
// subnet hierarchy. A subnet has one container, so the default is one2many.
func IPAMBuiltinRelations() []BuiltinRelationSpec {
	return []BuiltinRelationSpec{
		{ParentModel: string(ModelIPAMScope), ChildModel: string(ModelIPAMSubnet), RelationTypeName: BuiltinPartOfRelation, Constraint: model.ConstraintOne2Many, LegacyConstraints: []model.Constraint{model.ConstraintMany2Many}},
		{ParentModel: string(ModelIPAMSubnet), ChildModel: string(ModelIPAMSubnet), RelationTypeName: BuiltinPartOfRelation, Constraint: model.ConstraintOne2Many, AllowSelf: true},
		{ParentModel: string(ModelIPAMSubnet), ChildModel: string(ModelIPAMAddress), RelationTypeName: BuiltinAllocatedRelation, Constraint: model.ConstraintOne2Many},
	}
}

// BuiltinModelSpec is a model a feature addresses by a fixed name.
//
// THE FEATURE DECLARES ITS OWN SHAPE and the model configuration module creates
// it — the direction the two modules already run in, where the model side knows
// nothing about who consumes a model.
type BuiltinModelSpec struct {
	Name  string
	Alias string

	// UniqueKey is the attribute that identifies an instance of the model.
	UniqueKey string

	// ShowKey is the attribute that labels an instance, cantor's show_id. A
	// model without one is labelled by its unique attribute, so a model whose
	// unique key is a UUID shows the UUID where a person expects a name.
	ShowKey string

	Attributes []BuiltinAttributeSpec

	// LegacyUniqueKeys and LegacyShowKeys name adopted legacy identity/label
	// attributes that remain valid on an existing deployment. The bootstrap
	// never rewrites them; the compatibility gate accepts them without drift.
	LegacyUniqueKeys []string
	LegacyShowKeys   []string
}

// The value-type codes the built-in specs use.
//
// THEY ARE THE CODES, not the value package's names, because the model
// configuration module's create path takes a code and translating here would
// put the same mapping in two packages.
const (
	builtinTextType     = "2"
	builtinIntType      = "0"
	builtinFloatType    = "1"
	builtinDateTimeType = "3"
	builtinBoolType     = "7"
)

// DCIMBuiltinModels is the data-centre tree's models and their attributes.
//
// THE NAMES ARE THE CONTRACT. cantor resolved these four by exactly these names
// and a deployment either had them or the feature answered 404; the port's
// DCIM code does the same, so a model created under a different name is a model
// the feature cannot see.
//
// Each model has its OWN name attribute, which is how a real deployment is
// shaped — a shared `name` bound to four models would make one attribute's
// uniqueness and display settings four models' problem at once.
func DCIMBuiltinModels() []BuiltinModelSpec {
	name := func(attr string) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: attr, ValueType: builtinTextType, IsIndex: true, IsUnique: true}
	}
	return []BuiltinModelSpec{
		{
			Name: string(ModelDCIMRegion), Alias: "region", UniqueKey: "uuid", ShowKey: "name",
			LegacyUniqueKeys: []string{"region_name", "name"},
			Attributes:       []BuiltinAttributeSpec{name("region_name")},
		},
		{
			Name: string(ModelDCIMIDC), Alias: "idc", UniqueKey: "uuid", ShowKey: "name",
			LegacyUniqueKeys: []string{"idc_name", "name"},
			Attributes:       []BuiltinAttributeSpec{name("idc_name")},
		},
		{
			Name: string(ModelDCIMServerRoom), Alias: "server_room", UniqueKey: "uuid", ShowKey: "name",
			LegacyUniqueKeys: []string{"room_name", "name"},
			Attributes:       []BuiltinAttributeSpec{name("room_name")},
		},
		{
			Name: string(ModelDCIMRack), Alias: "rack", UniqueKey: "uuid", ShowKey: "name",
			LegacyUniqueKeys: []string{"rack_name", "name"},
			Attributes: []BuiltinAttributeSpec{
				name("rack_name"),
				{Name: AttrUnitCount, ValueType: builtinIntType, IsIndex: true},
				{Name: AttrFreeUnitCount, ValueType: builtinIntType, IsIndex: true},
				{Name: AttrUnitSlotAbnormal, ValueType: builtinBoolType, IsIndex: true},
			},
		},
	}
}

// BuiltinDeviceAttributes are the attributes a DEVICE model needs to be placed
// in a rack.
//
// THEY ARE NOT BOUND TO ANYTHING, because which models are devices is the
// deployment's decision — a server, a switch and a firewall are the operator's
// models, and a bootstrap that guessed them would bind attributes to models it
// invented. They are created in the dictionary so the model configuration page
// has them to bind.
func BuiltinDeviceAttributes() []BuiltinAttributeSpec {
	return []BuiltinAttributeSpec{
		{Name: AttrUnitStart, ValueType: builtinIntType, IsIndex: true},
		{Name: AttrUnitCount, ValueType: builtinIntType, IsIndex: true},
	}
}

// IPAMBuiltinModels is the IP address management module's models and their
// attributes.
//
// A SUBNET IS IDENTIFIED BY ITS NAME, which is what a real deployment's model
// declares — cantor's own `add` requires a `name` and aborts without one. The
// range is an ordinary attribute; two subnets sharing one are refused by the
// overlap rule rather than by a uniqueness constraint, which is the rule that
// also catches two DIFFERENT ranges that collide.
//
// AN ADDRESS IS IDENTIFIED BY THE ADDRESS. cantor's deployment uses a
// generated `ipam_address_id`, which this port does not implement — see
// ErrAutoIncIDUnsupported — so an address's uniqueness is its value here. That
// is a tightening: cantor's surrogate key let the SAME address exist as two
// rows in two subnets, measured.
func IPAMBuiltinModels() []BuiltinModelSpec {
	// CANTOR'S MODELS CALL THE LABEL `name`. The port's first spec used
	// `scope_name`/`subnet_name`, while the console sends `name`; a deployment
	// built from the spec could not create a node the console could address.
	// The attribute is shared by both models, so it is indexed but not marked
	// unique — the MODEL's unique key is what identifies an instance.
	name := BuiltinAttributeSpec{Name: "name", ValueType: builtinTextType, IsIndex: true}
	return []BuiltinModelSpec{
		{
			Name: string(ModelIPAMScope), Alias: "scope", UniqueKey: "uuid", ShowKey: "name",
			LegacyUniqueKeys: []string{"name"},
			Attributes:       []BuiltinAttributeSpec{name},
		},
		{
			Name: string(ModelIPAMSubnet), Alias: "subnet", UniqueKey: "uuid", ShowKey: "name",
			LegacyUniqueKeys: []string{"name"},
			Attributes: []BuiltinAttributeSpec{
				name,
				{Name: AttrCIDR, ValueType: builtinTextType, IsIndex: true},
				// The four numbers are NUMERIC: the arithmetic that maintains
				// them compares and subtracts.
				{Name: AttrHostsCount, ValueType: builtinIntType, IsIndex: true},
				{Name: AttrAssignCount, ValueType: builtinIntType, IsIndex: true},
				{Name: AttrUsedCount, ValueType: builtinIntType, IsIndex: true},
				{Name: AttrFreeCount, ValueType: builtinIntType, IsIndex: true},
				// The rest of cantor's subnet shape. The console edits only the
				// ones it shows; import and the instance form can use the rest.
				{Name: AttrSubnetMask, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrGateway, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrOperationalStatus, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrVLANID, ValueType: builtinIntType, IsIndex: true},
				{Name: AttrVRF, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrSubnetUsage, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrComments, ValueType: builtinTextType, IsIndex: false},
				{Name: AttrIPRangeStart, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrIPRangeEnd, ValueType: builtinTextType, IsIndex: true},
			},
		},
		{
			Name: string(ModelIPAMAddress), Alias: "address", UniqueKey: "uuid", ShowKey: "name",
			LegacyUniqueKeys: []string{"ip", "ipam_address_id"},
			Attributes: []BuiltinAttributeSpec{
				{Name: AttrIP, ValueType: builtinTextType, IsIndex: true, IsUnique: true, LegacyNonUnique: true},
				name,
				{Name: AttrDescription, ValueType: builtinTextType, IsIndex: false},
				// A status is an ordinary indexable number here; making it a
				// choice would need the choice tables populated, and cantor's
				// own deployment stores it as a number.
				{Name: AttrAssignStatus, ValueType: builtinIntType, IsIndex: true},
				{Name: AttrIsUsed, ValueType: builtinBoolType, IsIndex: true},
				{Name: AttrGateway, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrSubnetMask, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrMACAddress, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrUsage, ValueType: builtinTextType, IsIndex: true},
				{Name: AttrUseObj, ValueType: builtinTextType, IsIndex: true},
			},
		},
	}
}

// IPAMModelNames is what a bootstrap passes to create the module's models, in
// the order the tree nests: a scope holds subnets, a subnet holds addresses.
func IPAMModelNames() []BuiltinModel {
	return []BuiltinModel{ModelIPAMScope, ModelIPAMSubnet, ModelIPAMAddress}
}

// ServiceBuiltinModels is the three-layer service template described by
// RFC-011. The layers are created only by an explicit bootstrap; a deployment
// that already has its own service models keeps them.
//
// EACH LAYER HAS ITS OWN IDENTITY ATTRIBUTE, following the DCIM models rather
// than sharing one `code`: the attribute dictionary is shared, so a single
// unique `code` would make three models' uniqueness one attribute's problem.
// The display name is the ordinary `name` attribute; the RFC's `code` is the
// model's unique key.
func ServiceBuiltinModels() []BuiltinModelSpec {
	identity := func(attr string) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: attr, ValueType: builtinTextType, IsIndex: true, IsUnique: true}
	}
	text := func(attr string) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: attr, ValueType: builtinTextType, IsIndex: true}
	}
	owner := func() BuiltinAttributeSpec {
		return BuiltinAttributeSpec{
			Name: "owner", ValueType: builtinTextType, IsIndex: true,
			ReferenceTypeName: BuiltinOwnerReferenceModel,
		}
	}
	alias := func() BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: "alias", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"}
	}
	return []BuiltinModelSpec{
		{
			Name: string(ModelBusinessService), Alias: "业务服务",
			UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"business_service_code"},
			Attributes: []BuiltinAttributeSpec{
				identity("business_service_code"),
				text("name"),
				alias(),
				owner(),
				text("criticality"),
			},
		},
		{
			Name: string(ModelApplicationService), Alias: "应用服务",
			UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"application_service_code"},
			Attributes: []BuiltinAttributeSpec{
				identity("application_service_code"),
				text("name"),
				alias(),
				text("service_type"),
				text("protocol"),
				owner(),
				text("criticality"),
				text("environment"),
			},
		},
		{
			Name: string(ModelServiceInstance), Alias: "服务实例",
			UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"service_instance_code"},
			Attributes: []BuiltinAttributeSpec{
				identity("service_instance_code"),
				text("name"),
				alias(),
				text("version"),
				text("status"),
				{Name: "source_system", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
				{Name: "observed_at", ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
				{Name: "lifecycle_status", ValueType: builtinTextType, IsIndex: true, Ownership: "curated", Choices: []BuiltinChoice{
					{Value: "planned", Label: "规划中"},
					{Value: "in_use", Label: "使用中"},
					{Value: "maintenance", Label: "维护中"},
					{Value: "retired", Label: "已退役"},
					{Value: "archived", Label: "已归档"},
				}},
			},
		},
	}
}

// ServiceBuiltinRelations is the three-layer graph's fixed spine:
//
//	business_service -CONTAINS-> application_service -HAS_INSTANCE-> service_instance
//	application_service -CALLS-> application_service
//
// The CALLS pair is a model self-pair (a caller and a callee are both
// application services); AllowSelf is what lets the bootstrap create it, while
// the public API still refuses a self-pair by default.
//
// RUNS_ON (instance -> host), DEPLOYED_TO (application -> cluster/environment)
// and ownership are deliberately NOT declared here: the host, cluster and
// team/member model names are the deployment's choice. The vocabulary command
// provisions the words; the declarations are created when those models exist.
func ServiceBuiltinRelations() []BuiltinRelationSpec {
	return []BuiltinRelationSpec{
		{ParentModel: string(ModelBusinessService), ChildModel: string(ModelApplicationService), RelationTypeName: BuiltinPartOfRelation, Constraint: model.ConstraintOne2Many},
		{ParentModel: string(ModelApplicationService), ChildModel: string(ModelServiceInstance), RelationTypeName: BuiltinHasInstanceRelation, Constraint: model.ConstraintOne2Many},
		{ParentModel: string(ModelApplicationService), ChildModel: string(ModelApplicationService), RelationTypeName: BuiltinCallsRelation, Constraint: model.ConstraintMany2Many, AllowSelf: true},
	}
}

// HostPlatformBuiltinModels is the AIOps core: one host model for physical
// servers, virtual machines and cloud instances, one platform model for the
// management/deployment domain, and one cluster model for interposed failure
// domains.
//
// The attribute dictionary is shared, so every model has its own identity
// attribute (host_uuid, platform_code, cluster_code). Governance attributes
// are shared by name and kept curated; source facts are source_owned so the
// Projection API can write them. host_kind/tenancy/classification evidence
// are source-owned facts classified from platform/cloud evidence.
func HostPlatformBuiltinModels() []BuiltinModelSpec {
	text := func(name string, index bool) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: name, ValueType: builtinTextType, IsIndex: index}
	}
	sourceText := func(name string, index bool) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: name, ValueType: builtinTextType, IsIndex: index, Ownership: "source_owned"}
	}
	governance := func() []BuiltinAttributeSpec {
		return []BuiltinAttributeSpec{
			{Name: "environment", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "owner_team", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "owner", ValueType: builtinTextType, IsIndex: true, Ownership: "curated", ReferenceTypeName: BuiltinOwnerReferenceModel},
			{Name: "criticality", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "lifecycle_status", ValueType: builtinTextType, IsIndex: true, Ownership: "curated", Choices: []BuiltinChoice{
				{Value: "planned", Label: "规划中"},
				{Value: "in_use", Label: "使用中"},
				{Value: "maintenance", Label: "维护中"},
				{Value: "retired", Label: "已退役"},
				{Value: "archived", Label: "已归档"},
			}},
		}
	}
	hostAttrs := []BuiltinAttributeSpec{
		{Name: AttrHostUUID, ValueType: builtinTextType, IsIndex: true, IsUnique: true, Required: true, Ownership: "system"},
		text("name", true),
		{Name: "hostname", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: AttrHostKind, ValueType: builtinTextType, IsIndex: true, Required: true, Ownership: "source_owned", Choices: []BuiltinChoice{
			{Value: "physical_server", Label: "物理机"},
			{Value: "virtual_machine", Label: "虚拟机"},
			{Value: "cloud_instance", Label: "云主机"},
		}},
		{Name: AttrTenancy, ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned", Choices: []BuiltinChoice{
			{Value: "shared", Label: "共享"},
			{Value: "dedicated_host", Label: "专属宿主机"},
			{Value: "bare_metal", Label: "裸金属"},
		}},
		{Name: AttrKindEvidenceSrc, ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: AttrKindObservedAt, ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
		{Name: AttrKindConfidence, ValueType: builtinFloatType, IsIndex: false, Ownership: "source_owned"},
		{Name: "os", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "os_version", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "arch", ValueType: builtinTextType, IsIndex: false, Ownership: "source_owned"},
		{Name: "kernel_version", ValueType: builtinTextType, IsIndex: false, Ownership: "source_owned"},
		{Name: "cpu_count", ValueType: builtinIntType, IsIndex: true, Ownership: "source_owned"},
		{Name: "mem_total_bytes", ValueType: builtinFloatType, IsIndex: false, Ownership: "source_owned"},
		{Name: "disk_total_bytes", ValueType: builtinFloatType, IsIndex: false, Ownership: "source_owned"},
		{Name: "ip_addresses", ValueType: builtinTextType, IsIndex: true, IsList: true, Ownership: "source_owned"},
		{Name: "serial_number", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "vendor", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "model", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "asset_tag", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "idc", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "rack", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "rack_unit_start", ValueType: builtinIntType, IsIndex: false, Ownership: "source_owned"},
		{Name: "rack_unit_count", ValueType: builtinIntType, IsIndex: false, Ownership: "source_owned"},
		{Name: AttrHypervisorType, ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned", Choices: []BuiltinChoice{
			{Value: "kvm", Label: "KVM"},
			{Value: "vmware", Label: "VMware"},
			{Value: "hyperv", Label: "Hyper-V"},
			{Value: "xen", Label: "Xen"},
			{Value: "hci", Label: "HCI"},
			{Value: "other", Label: "其他"},
		}},
		{Name: "vm_uuid", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "cloud_provider", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "cloud_account", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "region", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "zone", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "instance_type", ValueType: builtinTextType, IsIndex: false, Ownership: "source_owned"},
		{Name: "instance_id", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "dedicated_host_id", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "source_system", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "observed_at", ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
	}
	hostAttrs = append(hostAttrs, governance()...)
	hostAttrs = append(hostAttrs, standardModelFields()...)

	platformAttrs := []BuiltinAttributeSpec{
		{Name: AttrPlatformCode, ValueType: builtinTextType, IsIndex: true, IsUnique: true, Ownership: "system"},
		text("name", true),
		{Name: AttrPlatformType, ValueType: builtinTextType, IsIndex: true, Required: true, Ownership: "source_owned", Choices: []BuiltinChoice{
			{Value: "bare_metal", Label: "裸金属"},
			{Value: "virtualization", Label: "虚拟化"},
			{Value: "hci", Label: "超融合"},
			{Value: "private_cloud", Label: "私有云"},
			{Value: "public_cloud", Label: "公有云"},
			{Value: "other", Label: "其他"},
		}},
		{Name: AttrPlatformVendor, ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		sourceText("product", false),
		sourceText("version", false),
		sourceText("scope", false),
		sourceText("tenant", true),
		sourceText("account", true),
		sourceText("region", true),
		sourceText("endpoint", false),
		sourceText("console_url", false),
		{Name: "source_system", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "observed_at", ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
	}
	platformAttrs = append(platformAttrs, governance()...)
	platformAttrs = append(platformAttrs, standardModelFields()...)

	clusterAttrs := []BuiltinAttributeSpec{
		{Name: AttrClusterCode, ValueType: builtinTextType, IsIndex: true, IsUnique: true, Ownership: "system"},
		text("name", true),
		{Name: AttrClusterType, ValueType: builtinTextType, IsIndex: true, Required: true, Ownership: "source_owned", Choices: []BuiltinChoice{
			{Value: "virtualization", Label: "虚拟化集群"},
			{Value: "hci", Label: "超融合集群"},
			{Value: "kubernetes", Label: "Kubernetes 集群"},
			{Value: "database", Label: "数据库集群"},
			{Value: "other", Label: "其他"},
		}},
		sourceText("version", false),
		sourceText("endpoint", false),
		{Name: "source_system", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "observed_at", ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
	}
	clusterAttrs = append(clusterAttrs, governance()...)
	clusterAttrs = append(clusterAttrs, standardModelFields()...)

	return []BuiltinModelSpec{
		{Name: string(ModelHost), Alias: "主机", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"host_uuid", "external_id", "uuid"}, LegacyShowKeys: []string{"hostname"}, Attributes: hostAttrs},
		{Name: string(ModelPlatform), Alias: "平台", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"platform_code"}, Attributes: platformAttrs},
		{Name: string(ModelCluster), Alias: "集群", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"cluster_code"}, Attributes: clusterAttrs},
	}
}

// HostPlatformBuiltinRelations is the core AIOps graph within the three
// models. RUNS_ON is a self-pair (VM/cloud host -> physical host), so
// AllowSelf and a many-to-many constraint are both required: CMDB's
// one-to-many rule would force the target physical host to have one source.
func HostPlatformBuiltinRelations() []BuiltinRelationSpec {
	// RULING (M0): CMDB's model graph allows only one rule for a model pair
	// and rejects any opposite-direction pair as a cycle. The AIOps failure
	// propagation direction therefore owns the pairs:
	//
	//	host -> platform  DEPLOYED_TO (members are read as incoming edges)
	//	host -> cluster   DEPLOYED_TO
	//	cluster -> platform DEPLOYED_TO
	//
	// A reverse platform/cluster --HAS_MEMBER--> host rule cannot coexist with
	// these propagating edges in the current graph, so physical-node membership
	// is represented by the same DEPLOYED_TO edge (and reported as reverse
	// membership by readers). HAS_MEMBER remains for pairs without a reverse
	// propagating rule.
	return []BuiltinRelationSpec{
		{ParentModel: string(ModelHost), ChildModel: string(ModelHost), RelationTypeName: BuiltinRunsOnRelation, Constraint: model.ConstraintMany2Many, AllowSelf: true},
		{ParentModel: string(ModelHost), ChildModel: string(ModelPlatform), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelHost), ChildModel: string(ModelCluster), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelCluster), ChildModel: string(ModelPlatform), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
	}
}

// AIOpsCrossBuiltinRelations connects the host/platform/cluster core to the
// existing DCIM and three-layer service models.
func AIOpsCrossBuiltinRelations() []BuiltinRelationSpec {
	return []BuiltinRelationSpec{
		{ParentModel: string(ModelDCIMRack), ChildModel: string(ModelHost), RelationTypeName: BuiltinLocationRelation, Constraint: model.ConstraintOne2Many},
		{ParentModel: string(ModelServiceInstance), ChildModel: string(ModelHost), RelationTypeName: BuiltinRunsOnRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelApplicationService), ChildModel: string(ModelPlatform), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelApplicationService), ChildModel: string(ModelCluster), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
	}
}

// K8sBuiltinModels defines the stable Kubernetes cluster, node and workload
// CIs. `k8s_cluster` is the Kubernetes cluster/failure-domain model;
// k8s_node and k8s_workload never replace host or service_instance.
func K8sBuiltinModels() []BuiltinModelSpec {
	text := func(name string, index bool) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: name, ValueType: builtinTextType, IsIndex: index}
	}
	sourceText := func(name string, index bool) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: name, ValueType: builtinTextType, IsIndex: index, Ownership: "source_owned"}
	}
	governance := func() []BuiltinAttributeSpec {
		return []BuiltinAttributeSpec{
			{Name: "environment", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "owner_team", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "owner", ValueType: builtinTextType, IsIndex: true, Ownership: "curated", ReferenceTypeName: BuiltinOwnerReferenceModel},
			{Name: "criticality", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "lifecycle_status", ValueType: builtinTextType, IsIndex: true, Ownership: "curated", Choices: []BuiltinChoice{
				{Value: "planned", Label: "规划中"},
				{Value: "in_use", Label: "使用中"},
				{Value: "maintenance", Label: "维护中"},
				{Value: "retired", Label: "已退役"},
				{Value: "archived", Label: "已归档"},
			}},
		}
	}
	clusterAttrs := []BuiltinAttributeSpec{
		{Name: "external_id", ValueType: builtinTextType, IsIndex: true, Required: true, Ownership: "source_owned"},
		text("name", true),
		sourceText("cluster_uid", true),
		sourceText("version", false),
		sourceText("mode", true),
		sourceText("source_system", true),
		{Name: "observed_at", ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
	}
	clusterAttrs = append(clusterAttrs, governance()...)
	clusterAttrs = append(clusterAttrs, standardModelFields()...)

	nodeAttrs := []BuiltinAttributeSpec{
		{Name: AttrNodeUID, ValueType: builtinTextType, IsIndex: true, IsUnique: true, Ownership: "system", LegacyNonUnique: true, LegacyOwnerships: []string{"source_owned"}},
		text("name", true),
		sourceText("kubelet_version", false),
		{Name: "cpu_capacity_cores", ValueType: builtinFloatType, IsIndex: false, Ownership: "source_owned"},
		{Name: "memory_capacity_bytes", ValueType: builtinFloatType, IsIndex: false, Ownership: "source_owned"},
		sourceText("labels", false),
		{Name: "source_system", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "observed_at", ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
	}
	nodeAttrs = append(nodeAttrs, governance()...)
	nodeAttrs = append(nodeAttrs, standardModelFields()...)

	workloadAttrs := []BuiltinAttributeSpec{
		{Name: AttrWorkloadUID, ValueType: builtinTextType, IsIndex: true, IsUnique: true, Ownership: "system"},
		text("name", true),
		{Name: "workload_kind", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned", Choices: []BuiltinChoice{
			{Value: "deployment", Label: "Deployment"},
			{Value: "statefulset", Label: "StatefulSet"},
			{Value: "daemonset", Label: "DaemonSet"},
			{Value: "job", Label: "Job"},
			{Value: "cronjob", Label: "CronJob"},
			{Value: "other", Label: "其他"},
		}},
		sourceText("namespace", true),
		sourceText("labels", false),
		{Name: "source_system", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
		{Name: "observed_at", ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
	}
	workloadAttrs = append(workloadAttrs, governance()...)
	workloadAttrs = append(workloadAttrs, standardModelFields()...)

	return []BuiltinModelSpec{
		{Name: string(ModelK8sCluster), Alias: "K8s 集群", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"external_id"}, Attributes: clusterAttrs},
		{Name: string(ModelK8sNode), Alias: "K8s 节点", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"node_uid"}, LegacyShowKeys: []string{"node_name"}, Attributes: nodeAttrs},
		{Name: string(ModelK8sWorkload), Alias: "K8s 工作负载", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"workload_uid"}, Attributes: workloadAttrs},
	}
}

// DependencyBuiltinModels defines minimal DB/cache/MQ models. Managed cloud
// instances are represented here rather than as host CIs.
func DependencyBuiltinModels() []BuiltinModelSpec {
	text := func(name string, index bool) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: name, ValueType: builtinTextType, IsIndex: index}
	}
	sourceText := func(name string, index bool) BuiltinAttributeSpec {
		return BuiltinAttributeSpec{Name: name, ValueType: builtinTextType, IsIndex: index, Ownership: "source_owned"}
	}
	base := func(identityAttr, codeAttr string) []BuiltinAttributeSpec {
		attrs := []BuiltinAttributeSpec{
			{Name: identityAttr, ValueType: builtinTextType, IsIndex: true, IsUnique: true, Ownership: "system"},
			text("name", true),
			sourceText("engine", true),
			sourceText("version", false),
			sourceText("instance_id", true),
			{Name: "source_system", ValueType: builtinTextType, IsIndex: true, Ownership: "source_owned"},
			{Name: "observed_at", ValueType: builtinDateTimeType, IsIndex: true, Ownership: "source_owned"},
		}
		_ = codeAttr
		attrs = append(attrs, []BuiltinAttributeSpec{
			{Name: "environment", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "owner_team", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "owner", ValueType: builtinTextType, IsIndex: true, Ownership: "curated", ReferenceTypeName: BuiltinOwnerReferenceModel},
			{Name: "criticality", ValueType: builtinTextType, IsIndex: true, Ownership: "curated"},
			{Name: "lifecycle_status", ValueType: builtinTextType, IsIndex: true, Ownership: "curated", Choices: []BuiltinChoice{
				{Value: "planned", Label: "规划中"},
				{Value: "in_use", Label: "使用中"},
				{Value: "maintenance", Label: "维护中"},
				{Value: "retired", Label: "已退役"},
				{Value: "archived", Label: "已归档"},
			}},
		}...)
		attrs = append(attrs, standardModelFields()...)
		return attrs
	}
	return []BuiltinModelSpec{
		{Name: string(ModelDatabase), Alias: "数据库", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"database_code"}, Attributes: base(AttrDatabaseCode, "database_code")},
		{Name: string(ModelCache), Alias: "缓存", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"cache_code"}, Attributes: base(AttrCacheCode, "cache_code")},
		{Name: string(ModelMessageQueue), Alias: "消息队列", UniqueKey: "uuid", ShowKey: "name", LegacyUniqueKeys: []string{"mq_code"}, Attributes: base(AttrMQCode, "mq_code")},
	}
}

// K8sBuiltinRelations defines the K8s node/workload graph over k8s_cluster,
// service_instance and host.
func K8sBuiltinRelations() []BuiltinRelationSpec {
	// Kubernetes uses k8s_cluster as its cluster model. Keep the propagating
	// DEPLOYED_TO direction from nodes/workloads to the cluster (the same shape
	// as host -> cluster); membership is read as incoming edges to k8s_cluster.
	return []BuiltinRelationSpec{
		{ParentModel: string(ModelK8sNode), ChildModel: string(ModelK8sCluster), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelK8sNode), ChildModel: string(ModelHost), RelationTypeName: BuiltinRunsOnRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelServiceInstance), ChildModel: string(ModelK8sNode), RelationTypeName: BuiltinRunsOnRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelK8sWorkload), ChildModel: string(ModelK8sCluster), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelK8sWorkload), ChildModel: string(ModelServiceInstance), RelationTypeName: BuiltinHasInstanceRelation, Constraint: model.ConstraintOne2Many},
	}
}

// DependencyBuiltinRelations connects service applications to database/cache/
// MQ models and those managed services to platform or hosting host.
func DependencyBuiltinRelations() []BuiltinRelationSpec {
	const dependsOn = "DEPENDS_ON"
	const replicatesTo = "REPLICATES_TO"
	return []BuiltinRelationSpec{
		{ParentModel: string(ModelApplicationService), ChildModel: string(ModelDatabase), RelationTypeName: dependsOn, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelApplicationService), ChildModel: string(ModelCache), RelationTypeName: dependsOn, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelApplicationService), ChildModel: string(ModelMessageQueue), RelationTypeName: dependsOn, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelDatabase), ChildModel: string(ModelPlatform), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelCache), ChildModel: string(ModelPlatform), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelMessageQueue), ChildModel: string(ModelPlatform), RelationTypeName: BuiltinDeployedToRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelDatabase), ChildModel: string(ModelHost), RelationTypeName: BuiltinRunsOnRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelCache), ChildModel: string(ModelHost), RelationTypeName: BuiltinRunsOnRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelMessageQueue), ChildModel: string(ModelHost), RelationTypeName: BuiltinRunsOnRelation, Constraint: model.ConstraintMany2Many},
		{ParentModel: string(ModelDatabase), ChildModel: string(ModelDatabase), RelationTypeName: replicatesTo, Constraint: model.ConstraintMany2Many, AllowSelf: true},
	}
}

// AllBuiltinModels is every model the admin bootstrap creates. The explicit
// endpoint and the CLI command share it so the two cannot drift.
func AllBuiltinModels() []BuiltinModelSpec {
	out := make([]BuiltinModelSpec, 0, len(DCIMBuiltinModels())+len(IPAMBuiltinModels())+len(ServiceBuiltinModels())+len(HostPlatformBuiltinModels())+len(K8sBuiltinModels())+len(DependencyBuiltinModels()))
	out = append(out, DCIMBuiltinModels()...)
	out = append(out, IPAMBuiltinModels()...)
	out = append(out, ServiceBuiltinModels()...)
	out = append(out, HostPlatformBuiltinModels()...)
	out = append(out, K8sBuiltinModels()...)
	out = append(out, DependencyBuiltinModels()...)
	return out
}

// AllBuiltinRelations is every model relation the admin bootstrap creates.
func AllBuiltinRelations() []BuiltinRelationSpec {
	out := make([]BuiltinRelationSpec, 0, len(DCIMBuiltinRelations())+len(IPAMBuiltinRelations())+len(ServiceBuiltinRelations())+len(HostPlatformBuiltinRelations())+len(AIOpsCrossBuiltinRelations())+len(K8sBuiltinRelations())+len(DependencyBuiltinRelations()))
	out = append(out, DCIMBuiltinRelations()...)
	out = append(out, IPAMBuiltinRelations()...)
	out = append(out, ServiceBuiltinRelations()...)
	out = append(out, HostPlatformBuiltinRelations()...)
	out = append(out, AIOpsCrossBuiltinRelations()...)
	out = append(out, K8sBuiltinRelations()...)
	out = append(out, DependencyBuiltinRelations()...)
	return out
}
