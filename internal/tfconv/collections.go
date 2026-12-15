package tfconv

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Nested values. E is a generated element struct with tfsdk tags.

// Elements decodes a list into element structs. Null or unknown gives nil.
func Elements[E any](ctx context.Context, l types.List, diags *diag.Diagnostics) []E {
	if !Known(l) {
		return nil
	}
	var out []E
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

// ListFrom encodes element structs. A nil slice gives a null list.
func ListFrom[E any](ctx context.Context, attrTypes map[string]attr.Type, elems []E, diags *diag.Diagnostics) types.List {
	t := types.ObjectType{AttrTypes: attrTypes}
	if elems == nil {
		return types.ListNull(t)
	}
	l, d := types.ListValueFrom(ctx, t, elems)
	diags.Append(d...)
	return l
}

// HasElements reports whether a list is known and not empty.
func HasElements(v types.List) bool { return Known(v) && len(v.Elements()) > 0 }

// Tail returns all entries but the first, for a read that skips the primary entry.
func Tail[T any](s []T) []T {
	if len(s) <= 1 {
		return nil
	}
	return s[1:]
}

// ListOr returns v, or a null list of elem when v has no element type. A zero types.List has none.
func ListOr(v types.List, elem attr.Type) types.List {
	if v.ElementType(context.Background()) == nil {
		return types.ListNull(elem)
	}
	return v
}

// SetStringList sends a list of strings. A null, unknown or empty list sends nothing,
// so an API that rejects an empty array never sees one.
func SetStringList[T ~string](ctx context.Context, dst *[]T, v types.List, diags *diag.Diagnostics) {
	if !Known(v) {
		return
	}
	var out []T
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	if len(out) > 0 {
		*dst = out
	}
}

// SetStringSet sends a set of strings. A null, unknown or empty set sends nothing.
func SetStringSet[T ~string](ctx context.Context, dst *[]T, v types.Set, diags *diag.Diagnostics) {
	if !Known(v) {
		return
	}
	var out []T
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	if len(out) > 0 {
		*dst = out
	}
}

// SetStringSetPointer sends a set of strings to an optional field. A null, unknown or empty set sends nothing.
func SetStringSetPointer[T ~string](ctx context.Context, dst **[]T, v types.Set, diags *diag.Diagnostics) {
	if !Known(v) {
		return
	}
	var out []T
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	if len(out) > 0 {
		*dst = &out
	}
}

// StringSetFrom encodes a set of strings. A nil slice gives a null set.
func StringSetFrom[T ~string](ctx context.Context, elems []T, diags *diag.Diagnostics) types.Set {
	if elems == nil {
		return types.SetNull(types.StringType)
	}
	vals := make([]attr.Value, 0, len(elems))
	for _, e := range elems {
		vals = append(vals, types.StringValue(string(e)))
	}
	l, d := types.SetValue(types.StringType, vals)
	diags.Append(d...)
	return l
}

// SetElements decodes a set into element structs. Null or unknown gives nil.
func SetElements[E any](ctx context.Context, l types.Set, diags *diag.Diagnostics) []E {
	if !Known(l) {
		return nil
	}
	var out []E
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

// SetFrom encodes element structs. A nil slice gives a null set.
func SetFrom[E any](ctx context.Context, attrTypes map[string]attr.Type, elems []E, diags *diag.Diagnostics) types.Set {
	t := types.ObjectType{AttrTypes: attrTypes}
	if elems == nil {
		return types.SetNull(t)
	}
	l, d := types.SetValueFrom(ctx, t, elems)
	diags.Append(d...)
	return l
}

// SortedList returns vals as a list sorted by their text. Nil gives an empty list, not null.
func SortedList(elem attr.Type, vals []attr.Value, diags *diag.Diagnostics) types.List {
	vals = slices.SortedFunc(slices.Values(vals), func(a, b attr.Value) int { return strings.Compare(a.String(), b.String()) })
	l, d := types.ListValue(elem, vals)
	diags.Append(d...)
	return l
}
