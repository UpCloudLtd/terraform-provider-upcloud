package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// TestSetStringSetFunc checks that a pointer field gets the pointer setter, so an omitted field stays nil.
func TestSetStringSetFunc(t *testing.T) {
	t.Parallel()
	if got := setStringSetFunc(openapi.Field{}); got != "SetStringSet" {
		t.Errorf("plain field: got %s", got)
	}
	if got := setStringSetFunc(openapi.Field{IsPointer: true}); got != "SetStringSetPointer" {
		t.Errorf("pointer field: got %s", got)
	}
}
