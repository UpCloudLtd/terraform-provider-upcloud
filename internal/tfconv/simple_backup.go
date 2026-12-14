package tfconv

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SetSimpleBackup sets the simple_backup string from the block: time,plan, or no for an empty block.
// A null block sends nothing, so the API keeps its default. An incomplete block is an error.
func SetSimpleBackup[T ~string](ctx context.Context, v types.Set, dst **T, diags *diag.Diagnostics) {
	if !Known(v) {
		return
	}
	s := "no"
	for _, e := range v.Elements() {
		o, ok := e.(types.Object)
		if !ok {
			continue
		}
		t, tok := o.Attributes()["time"].(types.String)
		p, pok := o.Attributes()["plan"].(types.String)
		if !tok || !pok || !Known(t) || !Known(p) {
			// Reject incomplete settings instead of silently disabling backups.
			diags.AddError("Invalid simple backup", "simple_backup needs both time and plan")
			return
		}
		s = t.ValueString() + "," + p.ValueString()
	}
	x := T(s)
	*dst = &x
}

// SimpleBackupFrom reads the simple_backup string as a set block of one time and plan. No block is an empty set.
func SimpleBackupFrom[T ~string](s *T, elem map[string]attr.Type, diags *diag.Diagnostics) types.Set {
	objType := types.ObjectType{AttrTypes: elem}
	if s == nil || string(*s) == "no" {
		return types.SetValueMust(objType, []attr.Value{})
	}
	parts := strings.Split(string(*s), ",")
	const simpleBackupParts = 2 // time and plan
	if len(parts) != simpleBackupParts {
		diags.AddError("Invalid simple backup", fmt.Sprintf("expected time,plan, got %q", string(*s)))
		return types.SetNull(objType)
	}
	obj := types.ObjectValueMust(elem, map[string]attr.Value{"time": types.StringValue(parts[0]), "plan": types.StringValue(parts[1])})
	return types.SetValueMust(objType, []attr.Value{obj})
}
