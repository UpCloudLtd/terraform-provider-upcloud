package tfconv

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// JoinID returns the id of a child resource: the parent id, a slash, and the child key.
func JoinID(parent, key types.String) types.String {
	return types.StringValue(parent.ValueString() + "/" + key.ValueString())
}

// SplitID returns the parent id and the child key of a JoinID id. It adds an error to diags
// when the id is not two non-empty parts.
func SplitID(id types.String, diags *diag.Diagnostics) (parent, key types.String) {
	p, k, ok := strings.Cut(id.ValueString(), "/")
	if !ok || p == "" || k == "" || strings.Contains(k, "/") {
		diags.AddError("Invalid id", fmt.Sprintf("want PARENT/KEY, got %q", id.ValueString()))
		return types.StringNull(), types.StringNull()
	}
	return types.StringValue(p), types.StringValue(k)
}
