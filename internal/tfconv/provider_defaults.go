package tfconv

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SetManagedTitlePointer is SetManagedTitle for a pointer field of the request.
func SetManagedTitlePointer[T ~string](dst **T, v, hostname types.String) {
	var x T
	SetManagedTitle(&x, v, hostname)
	*dst = &x
}

// SetManagedTitle sets dst to v. An empty v defaults to the hostname plus a suffix.
// A long hostname is cut to 231 bytes and an ellipsis.
func SetManagedTitle[T ~string](dst *T, v, hostname types.String) {
	if v.ValueString() != "" {
		*dst = T(v.ValueString())
		return
	}
	const suffix = " (managed by terraform)"
	const maxLen = 255
	h := hostname.ValueString()
	if len(h)+len(suffix) > maxLen {
		h = h[:maxLen-len(suffix)-1] + "…"
	}
	*dst = T(h + suffix)
}
