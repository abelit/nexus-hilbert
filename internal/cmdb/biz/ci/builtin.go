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

	// ValueType is a value package code ("0" integer, "2" text, "7" boolean).
	// It travels as the code rather than as the type because the model
	// configuration module takes the code, and a translation here would be one
	// more place the two could disagree.
	ValueType string

	IsIndex  bool
	IsUnique bool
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
)

// DCIMBuiltinRelations is the fixed data-centre tree. The rack -> device edge is
// deliberately absent: which models are devices is the deployment's decision.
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
		{ParentModel: string(ModelIPAMScope), ChildModel: string(ModelIPAMSubnet), RelationTypeName: BuiltinPartOfRelation, Constraint: model.ConstraintOne2Many},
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
}

// The value-type codes the built-in specs use.
//
// THEY ARE THE CODES, not the value package's names, because the model
// configuration module's create path takes a code and translating here would
// put the same mapping in two packages.
const (
	builtinTextType = "2"
	builtinIntType  = "0"
	builtinBoolType = "7"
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
			Name: string(ModelDCIMRegion), Alias: "region", UniqueKey: "region_name",
			Attributes: []BuiltinAttributeSpec{name("region_name")},
		},
		{
			Name: string(ModelDCIMIDC), Alias: "idc", UniqueKey: "idc_name",
			Attributes: []BuiltinAttributeSpec{name("idc_name")},
		},
		{
			Name: string(ModelDCIMServerRoom), Alias: "server_room", UniqueKey: "room_name",
			Attributes: []BuiltinAttributeSpec{name("room_name")},
		},
		{
			Name: string(ModelDCIMRack), Alias: "rack", UniqueKey: "rack_name",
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
			Name: string(ModelIPAMScope), Alias: "scope", UniqueKey: "name",
			Attributes: []BuiltinAttributeSpec{name},
		},
		{
			Name: string(ModelIPAMSubnet), Alias: "subnet", UniqueKey: "name",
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
			Name: string(ModelIPAMAddress), Alias: "address", UniqueKey: AttrIP,
			Attributes: []BuiltinAttributeSpec{
				{Name: AttrIP, ValueType: builtinTextType, IsIndex: true, IsUnique: true},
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
	return []BuiltinModelSpec{
		{
			Name: string(ModelBusinessService), Alias: "业务服务",
			UniqueKey: "business_service_code", ShowKey: "name",
			Attributes: []BuiltinAttributeSpec{
				identity("business_service_code"),
				text("name"),
				text("owner"),
				text("criticality"),
			},
		},
		{
			Name: string(ModelApplicationService), Alias: "应用服务",
			UniqueKey: "application_service_code", ShowKey: "name",
			Attributes: []BuiltinAttributeSpec{
				identity("application_service_code"),
				text("name"),
				text("service_type"),
				text("protocol"),
				text("owner"),
				text("criticality"),
				text("environment"),
			},
		},
		{
			Name: string(ModelServiceInstance), Alias: "服务实例",
			UniqueKey: "service_instance_code", ShowKey: "name",
			Attributes: []BuiltinAttributeSpec{
				identity("service_instance_code"),
				text("name"),
				text("version"),
				text("status"),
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

// AllBuiltinModels is every model the admin bootstrap creates. The explicit
// endpoint and the CLI command share it so the two cannot drift.
func AllBuiltinModels() []BuiltinModelSpec {
	out := make([]BuiltinModelSpec, 0, len(DCIMBuiltinModels())+len(IPAMBuiltinModels())+len(ServiceBuiltinModels()))
	out = append(out, DCIMBuiltinModels()...)
	out = append(out, IPAMBuiltinModels()...)
	out = append(out, ServiceBuiltinModels()...)
	return out
}

// AllBuiltinRelations is every model relation the admin bootstrap creates.
func AllBuiltinRelations() []BuiltinRelationSpec {
	out := make([]BuiltinRelationSpec, 0, len(DCIMBuiltinRelations())+len(IPAMBuiltinRelations())+len(ServiceBuiltinRelations()))
	out = append(out, DCIMBuiltinRelations()...)
	out = append(out, IPAMBuiltinRelations()...)
	out = append(out, ServiceBuiltinRelations()...)
	return out
}
