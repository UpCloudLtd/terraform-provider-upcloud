package tfconv

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type value interface {
	IsNull() bool
	IsUnknown() bool
}

// Known reports a value that is neither null nor unknown. Generated code
// uses it to skip optional parent objects.
func Known(v value) bool { return !v.IsNull() && !v.IsUnknown() }

// Alloc returns *p and allocates it first when it is nil.
func Alloc[T any](p **T) *T {
	if *p == nil {
		*p = new(T)
	}
	return *p
}

// Grow appends n zero elements to *p and returns them. Each call adds to the list.
func Grow[T any](p *[]T, n int) []T {
	if *p == nil {
		*p = []T{} // an empty list is sent as [], not null, so the API clears it
	}
	start := len(*p) // two blocks over one v9 list append to each other
	*p = append(*p, make([]T, n)...)
	return (*p)[start:]
}

// KeepIfNull returns v, or prior when the response left v null.
func KeepIfNull(v, prior types.String) types.String {
	if v.IsNull() {
		return prior
	}
	return v
}

// FalseIfNull returns v, or false when the response left v null, as the API leaves out a false flag.
func FalseIfNull(v types.Bool) types.Bool {
	if v.IsNull() {
		return types.BoolValue(false)
	}
	return v
}

// EmptyIfNull returns v, or "" when the response left v null, as upstream reads a missing string.
func EmptyIfNull(v types.String) types.String {
	if v.IsNull() {
		return types.StringValue("")
	}
	return v
}

// EmptyList returns a known list with no elements of the object type attrs.
func EmptyList(attrs map[string]attr.Type) types.List {
	return types.ListValueMust(types.ObjectType{AttrTypes: attrs}, []attr.Value{})
}
