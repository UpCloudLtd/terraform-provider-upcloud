package tfconv

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// DefaultBool and DefaultString are the static defaults of a Computed attribute.
func DefaultBool(v bool) defaults.Bool { return booldefault.StaticBool(v) }

// PlanMod names a plan modifier for PlanString and PlanBool.
type PlanMod int

const (
	StateForUnknown PlanMod = iota // UseStateForUnknown: keep the state value in plans
	RequiresReplace                // RequiresReplace: a change replaces the server
	// NonNullStateForUnknown is UseNonNullStateForUnknown: keep a non-null state value in plans.
	// Use it for a computed child of a list block: a new element then plans unknown, not null.
	NonNullStateForUnknown
)

// PlanString returns the plan modifiers of a SetString attribute.
func PlanString(mods ...PlanMod) []planmodifier.String {
	var out []planmodifier.String
	for _, m := range mods {
		switch m {
		case StateForUnknown:
			out = append(out, stringplanmodifier.UseStateForUnknown())
		case NonNullStateForUnknown:
			out = append(out, stringplanmodifier.UseNonNullStateForUnknown())
		case RequiresReplace:
			out = append(out, stringplanmodifier.RequiresReplace())
		}
	}
	return out
}

// PlanBool returns the plan modifiers of a Bool attribute.
func PlanBool(mods ...PlanMod) []planmodifier.Bool {
	var out []planmodifier.Bool
	for _, m := range mods {
		switch m {
		case StateForUnknown:
			out = append(out, boolplanmodifier.UseStateForUnknown())
		case NonNullStateForUnknown:
			out = append(out, boolplanmodifier.UseNonNullStateForUnknown())
		case RequiresReplace:
			out = append(out, boolplanmodifier.RequiresReplace())
		}
	}
	return out
}

// PlanInt64 returns the plan modifiers of an Int64 attribute.
func PlanInt64(mods ...PlanMod) []planmodifier.Int64 {
	var out []planmodifier.Int64
	for _, m := range mods {
		switch m {
		case StateForUnknown:
			out = append(out, int64planmodifier.UseStateForUnknown())
		case NonNullStateForUnknown:
			out = append(out, int64planmodifier.UseNonNullStateForUnknown())
		case RequiresReplace:
			out = append(out, int64planmodifier.RequiresReplace())
		}
	}
	return out
}

// DefaultString is DefaultBool for a string attribute.
func DefaultString(v string) defaults.String { return stringdefault.StaticString(v) }

// RequiredList and RequiredSet are the validators of a required list or set
// block. A block cannot be Required in the framework, so it needs one element.
func RequiredList() []validator.List { return []validator.List{listvalidator.SizeAtLeast(1)} }

// MaxOneList is the validator of a block that holds one element at most, such as login.
func MaxOneList() []validator.List { return []validator.List{listvalidator.SizeAtMost(1)} }

// RequiredSet is RequiredList for a set block.
func RequiredSet() []validator.Set { return []validator.Set{setvalidator.SizeAtLeast(1)} }

// MaxOneSet allows at most one element in a set block.
func MaxOneSet() []validator.Set { return []validator.Set{setvalidator.SizeAtMost(1)} }
