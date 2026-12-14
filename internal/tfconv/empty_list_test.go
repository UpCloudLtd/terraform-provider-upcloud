package tfconv_test

import (
	"context"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/tfconv"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestEmptyListElements checks that a known empty list gives a non-nil slice, so a builder sends [].
func TestEmptyListElements(t *testing.T) {
	t.Parallel()
	var d diag.Diagnostics
	got := tfconv.Elements[struct{}](context.Background(), tfconv.EmptyList(map[string]attr.Type{"a": types.StringType}), &d)
	if d.HasError() || got == nil {
		t.Fatalf("Elements of an empty list = %v, diags %v; want a non-nil slice", got, d)
	}
}
