package codegen

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// ValidatorConfig is one String check of the validators option. A plain name needs no parameters.
// The parameters are for one_of (Values) and length (Min and Max).
type ValidatorConfig struct {
	Name   string   `yaml:"name"`
	Values []string `yaml:"values"`
	Min    *int     `yaml:"min"`
	Max    *int     `yaml:"max"`
}

// UnmarshalYAML accepts a check name, or a mapping with the name and its parameters.
// It rejects unknown and repeated keys, and min and max that are not whole numbers.
func (v *ValidatorConfig) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		v.Name = n.Value
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("validators: want a name or a mapping, got line %d", n.Line)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, val := n.Content[i], n.Content[i+1]
		if seen[key.Value] {
			return fmt.Errorf("validators: repeated key %q, line %d", key.Value, key.Line)
		}
		seen[key.Value] = true
		var err error
		switch key.Value {
		case "name":
			err = val.Decode(&v.Name)
		case "values":
			err = val.Decode(&v.Values)
		case "min", "max":
			if val.Tag != "!!int" {
				return fmt.Errorf("validators %s: want a whole number, got line %d", key.Value, val.Line)
			}
			var p int
			if err = val.Decode(&p); err == nil && key.Value == "min" {
				v.Min = &p
			} else if err == nil {
				v.Max = &p
			}
		default:
			return fmt.Errorf("validators: unknown key %q, line %d", key.Value, key.Line)
		}
		if err != nil {
			return fmt.Errorf("validators %s: %w", key.Value, err)
		}
	}
	return nil
}

// ResourceConfig describes one Terraform resource and its SDK operations.
type ResourceConfig struct {
	Name          string `yaml:"name"`
	SchemaVersion int    `yaml:"schema_version"`
	// Description is the schema description. The docs show it at the top of the resource page.
	Description string `yaml:"description"`
	Create      string `yaml:"create"`
	Read        string `yaml:"read"`
	Update      string `yaml:"update"` // Empty when handwritten code handles updates.
	Delete      string `yaml:"delete"` // Empty when handwritten code handles deletion.
	// Lifecycle default generates the resource with internal/crud: create, update and delete calls.
	Lifecycle    string `yaml:"lifecycle"`
	BeforeCreate string `yaml:"before_create"` // a Go function of the package: crud.Ops.BeforeCreate
	BeforeDelete string `yaml:"before_delete"` // a Go function of the package: crud.Ops.BeforeDelete
	AfterDelete  string `yaml:"after_delete"`  // a Go function of the package: crud.Ops.AfterDelete
	RetryBusy    bool   `yaml:"retry_busy"`    // wrap writes with the resource package's retryBusy helper
	// IDFrom names an attribute whose value is the id. Without it, the create response gives the id.
	IDFrom string `yaml:"id_from"`
	// UpdateAsCreate sends the create body on update. The update operation must equal the create operation.
	UpdateAsCreate bool `yaml:"update_as_create"`
	// DeleteEmpty names list blocks that the delete empties before it sends the create body. The delete
	// operation must equal the create operation.
	DeleteEmpty []string `yaml:"delete_empty"`
	// Derive all maps every top-level field of the spec, see Derive. It also takes validators from the spec.
	Derive string `yaml:"derive"`
	// SetBy maps an attribute to the operation that sets it after the create, and on update when it changed.
	SetBy map[string]string `yaml:"set_by"`
	// Wait names the workflows that run after each write, until the API has applied it.
	Wait WaitConfig `yaml:"wait"`
	// Parent makes the resource a child of another resource: its id is PARENT/KEY.
	Parent *ParentConfig `yaml:"parent"`
	// DataSource generates a data source from the read operation. Create, update and delete are empty.
	DataSource bool `yaml:"data_source"`
	// Ephemeral generates an ephemeral resource from the read operation. It implies DataSource.
	Ephemeral  bool              `yaml:"ephemeral"`
	Attributes []AttributeConfig `yaml:"attributes"`
}

// WaitConfig names a workflow of package workflows for each write, such as registryRunning.
type WaitConfig struct {
	Create string `yaml:"create"`
	Update string `yaml:"update"`
	Delete string `yaml:"delete"`
}

// ParentConfig is the parent of a child resource. Attribute is the Terraform attribute that holds
// the parent id: the first path parameter of each operation. Key is the attribute that names the child:
// the last path parameter of read, update and delete.
type ParentConfig struct {
	Attribute string `yaml:"attribute"`
	Key       string `yaml:"key"`
}

// AttributeConfig maps a Terraform attribute to API fields and schema behavior.
// Collection children use relative paths. Object children can override absolute paths.
type AttributeConfig struct {
	Name              string            `yaml:"name"`
	Path              string            `yaml:"path"`
	CreateOnly        bool              `yaml:"create_only"`         // Keep configured values instead of reading them back.
	Block             string            `yaml:"block"`               // list or set.
	Action            string            `yaml:"action"`              // Constant list-element action, such as clone or attach.
	Default           *string           `yaml:"default"`             // Static scalar default. Requires Computed.
	Sensitive         bool              `yaml:"sensitive"`           // Hide the scalar in Terraform output.
	WriteOnly         bool              `yaml:"write_only"`          // Never stored: sent from the config. Renames to <name>_wo.
	PlanModifiers     []string          `yaml:"plan_modifiers"`      // state, nonnull_state or replace.
	Validators        []ValidatorConfig `yaml:"validators"`          // String checks, in order. See ValidatorConfig.
	FirstOf           string            `yaml:"first_of"`            // Read or write through the first nested list element.
	NoUpdate          bool              `yaml:"no_update"`           // Exclude the top-level attribute from update requests.
	BodyPath          string            `yaml:"body_path"`           // Absolute request path for an object child.
	Position          string            `yaml:"position"`            // Position sibling for storage_address.
	ProviderOnly      bool              `yaml:"provider_only"`       // Terraform-owned scalar without an API mapping.
	Description       string            `yaml:"description"`         // Schema description. It replaces the spec description of a top-level scalar.
	Type              string            `yaml:"type"`                // Provider-only scalar: String, Bool, or Int64.
	Codec             string            `yaml:"codec"`               // Special resource conversion, such as labels.
	Required          bool              `yaml:"required"`            // Override inferred requiredness.
	KeepPrior         bool              `yaml:"keep_prior"`          // Keep the prior String when an object read returns null.
	PreserveUUID      bool              `yaml:"preserve_uuid"`       // Keep a configured UUID spelling when it matches the API value.
	EmptyIfAbsent     bool              `yaml:"empty_if_absent"`     // Read a missing String as "", a missing top-level Bool as false.
	Computed          bool              `yaml:"computed"`            // Make the attribute Optional and Computed.
	Optional          bool              `yaml:"optional"`            // A list block that the API requires may be empty: no minimum of one element.
	NoComputed        bool              `yaml:"no_computed"`         // Keep an Optional attribute non-Computed.
	ResponsePath      string            `yaml:"response_path"`       // Alternate response path. Absolute for object children.
	ReadIndex         string            `yaml:"read_index"`          // first or rest.
	ReadWhen          map[string]string `yaml:"read_when"`           // Read only the elements whose fields have these values.
	ResponseOnly      bool              `yaml:"response_only"`       // Read this attribute without sending it in requests.
	ReadMatch         string            `yaml:"read_match"`          // equal or not_equal.
	ReadMatchOf       string            `yaml:"read_match_of"`       // List block whose first element supplies the matching ID.
	ReadMatchKey      string            `yaml:"read_match_key"`      // Response field compared with that ID.
	CreateDefault     string            `yaml:"create_default"`      // Named create helper: SetManagedTitle.
	CreateDefaultFrom string            `yaml:"create_default_from"` // String sibling consumed by the create helper.
	Collection        *CollectionConfig `yaml:"collection"`          // How workflows apply the changes of a top-level collection.
	// Ext holds the keys of registered extensions, such as address_in_subnet. Core parses none of them.
	// Ext holds the keys of registered extensions, such as address_in_subnet. Core parses none of them.
	Ext        map[string]yaml.Node `yaml:",inline"`
	Attributes []AttributeConfig    `yaml:"attributes"`
}

// CollectionConfig selects the applier of a collection. Members maps names to API groups. Same,
// Remove and Add apply a block whose elements are matched by search: keyed.Update. Key selects
// keyed.Indexed: API elements with a key, matched by key and then through the state.
type CollectionConfig struct {
	Members *MembersConfig `yaml:"members"`
	Same    *SameConfig    `yaml:"same"`
	Remove  *ElementCall   `yaml:"remove"` // runs for each state element that no plan element matches
	Add     *ElementCall   `yaml:"add"`    // runs for each plan element that no state element matches

	Key       string       `yaml:"key"`        // the Int64 attribute that is the API key
	Read      *ReadCall    `yaml:"read"`       // reads the API elements
	Identity  []Check      `yaml:"identity"`   // a state element is the API element
	CanModify []Check      `yaml:"can_modify"` // the API element can become the plan element
	Items     *ItemsConfig `yaml:"items"`      // a nested API list, held by first_of children and a rest block
	Modify    *ModifyCall  `yaml:"modify"`     // changes an API element in place
	Merge     *MergeConfig `yaml:"merge"`      // API values that the plan takes
}

// ReadCall reads the parent and returns its elements. Require is a condition on the response.
type ReadCall struct {
	ElementCall `yaml:",inline"`

	Require *Require `yaml:"require"`
}

// Require is a response field that must equal a value, and the error when it does not.
type Require struct {
	Message `yaml:",inline"`

	Path  string `yaml:"path"`
	Equal string `yaml:"equal"`
}

// Message is an error summary and detail.
type Message struct {
	Summary string `yaml:"summary"`
	Detail  string `yaml:"detail"`
}

// Check compares an element with the API element. Equal names an attribute that must be the same.
// Contains names a first_of attribute whose value an API item must hold.
type Check struct {
	Equal       string            `yaml:"equal"`
	Contains    string            `yaml:"contains"`
	When        map[string]string `yaml:"when"`         // the check applies when these API attributes have these values
	UnknownFrom string            `yaml:"unknown_from"` // state: an unknown plan value takes the state value
	SkipUnknown bool              `yaml:"skip_unknown"` // an unknown value passes
	SkipNull    bool              `yaml:"skip_null"`    // a null API value passes
}

// ItemsConfig is a nested API list. The first_of children of the block hold the first item, and
// Block, a child block with read_index rest, holds the rest.
type ItemsConfig struct {
	Block     string            `yaml:"block"`
	Key       []string          `yaml:"key"`        // item attributes that identify an item
	Compare   []Check           `yaml:"compare"`    // equal checks of items at the same position
	RESTWhen  map[string]string `yaml:"rest_when"`  // the rest block is allowed only when these plan attributes have these values
	RESTError Message           `yaml:"rest_error"` // the error otherwise
}

// ModifyCall changes an API element in place. The call is skipped when the body fields and the
// items are the same. Before the call, when ItemsWhen holds, RemoveItem and AddItem apply the
// item changes by key.
type ModifyCall struct {
	ElementCall `yaml:",inline"`

	ItemsWhen  map[string]string `yaml:"items_when"`
	RemoveItem *ElementCall      `yaml:"remove_item"`
	AddItem    *ElementCall      `yaml:"add_item"`
}

// MergeConfig is the plan preservation: copy attributes from the API element into the plan element.
// The first item and the planned rest items also take the API values.
type MergeConfig struct {
	Copy []string `yaml:"copy"`
}

// SameConfig says when a state element and a plan element are the same element. Equal fields
// must be equal. An UnchangedIfKnown field must not have a known planned change.
type SameConfig struct {
	Equal            []string `yaml:"equal"`
	UnchangedIfKnown []string `yaml:"unchanged_if_known"`
}

// ElementCall is one Arazzo workflow call per element, with a binding for each input.
type ElementCall struct {
	Workflow string                  `yaml:"workflow"`
	Inputs   map[string]InputBinding `yaml:"inputs"`
}

// InputBinding is the value of one workflow input. From is $parent.id, or $state.<attribute> in
// a remove and $plan.<attribute> in an add. Codec storage_address joins From and its position.
type InputBinding struct {
	From        string `yaml:"from"`
	Codec       string `yaml:"codec"`
	OmitEmpty   bool   `yaml:"omit_empty"`   // leave out a null, unknown or empty value
	OmitUnknown bool   `yaml:"omit_unknown"` // leave out a null or unknown value, send a known empty one

	// A request body input: the body object at Path gets Fields of the element. Items fills
	// the nested item list of the body object.
	Path   string      `yaml:"path"`
	Fields []BodyField `yaml:"fields"`
	Items  *BodyItems  `yaml:"items"`
}

// BodyField is an attribute sent in a request body. A plain string is the name.
type BodyField struct {
	Name      string            `yaml:"name"`
	When      map[string]string `yaml:"when"`       // send it only when these plan attributes have these values
	OmitEmpty bool              `yaml:"omit_empty"` // leave out a null, unknown or empty value
}

// UnmarshalYAML reads a plain string as the name.
func (f *BodyField) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		f.Name = n.Value
		return nil
	}
	type plain BodyField
	if err := n.Decode((*plain)(f)); err != nil {
		return fmt.Errorf("body field: %w", err)
	}
	return nil
}

// BodyItems sends the items of the element at Path, relative to the body object.
type BodyItems struct {
	Path   string      `yaml:"path"`
	Fields []BodyField `yaml:"fields"`
}

// MembersConfig maps a set of group names, such as tags, to API groups that list the resource as a member.
// Paths are JSON paths in the spec. Name and Members are relative to one group in Body.
type MembersConfig struct {
	Items       OperationPath `yaml:"items"` // the group array in the 200 response of a list operation
	Body        OperationPath `yaml:"body"`  // one group in a write request body
	Name        string        `yaml:"name"`
	Members     string        `yaml:"members"`
	List        string        `yaml:"list"` // Arazzo workflow IDs
	Create      WorkflowCall  `yaml:"create"`
	Modify      WorkflowCall  `yaml:"modify"`
	Delete      WorkflowCall  `yaml:"delete"`
	FoldCase    bool          `yaml:"fold_case"`    // look up groups by lowercase name
	DeleteEmpty bool          `yaml:"delete_empty"` // delete a group with no members left
	CaseWarning CaseWarning   `yaml:"case_warning"`
}

// CaseWarning is the warning when a group is reused with other casing.
type CaseWarning struct {
	Summary string `yaml:"summary"`
	Detail  string `yaml:"detail"` // one %s for the "new = existing" pairs
}

// OperationPath is a JSON path in the request body or the 200 response of a spec operation.
type OperationPath struct {
	Operation string `yaml:"operation"`
	Path      string `yaml:"path"`
}

// WorkflowCall is an Arazzo workflow and the binding of each input. A binding is $group,
// the whole group body, or $group.<path>, a field of the group.
type WorkflowCall struct {
	Workflow string            `yaml:"workflow"`
	Inputs   map[string]string `yaml:"inputs"`
}
