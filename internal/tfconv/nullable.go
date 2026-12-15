package tfconv

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"
)

// Nullable fields: a nullable.Nullable[T] is unset or null when Get fails.

// SetStringNullable writes a known string into dst.
func SetStringNullable[T ~string](dst *nullable.Nullable[T], v types.String) {
	if Known(v) {
		dst.Set(T(v.ValueString()))
	}
}

// StringFromNullable reads v as a string. An unset or null v gives a null string.
func StringFromNullable[T ~string](v nullable.Nullable[T]) types.String {
	x, err := v.Get()
	if err != nil {
		return types.StringNull()
	}
	return types.StringValue(string(x))
}

// SetSimpleBackupNullable writes the simple backup of v into dst. An unknown v leaves dst as it is.
func SetSimpleBackupNullable[T ~string](ctx context.Context, v types.Set, dst *nullable.Nullable[T], diags *diag.Diagnostics) {
	var p *T
	SetSimpleBackup(ctx, v, &p, diags)
	if p != nil {
		dst.Set(*p)
	}
}

// SimpleBackupFromNullable reads the simple backup set of v. An unset or null v gives an empty set.
func SimpleBackupFromNullable[T ~string](v nullable.Nullable[T], elem map[string]attr.Type, diags *diag.Diagnostics) types.Set {
	var p *T
	if x, err := v.Get(); err == nil {
		p = &x
	}
	return SimpleBackupFrom(p, elem, diags)
}
