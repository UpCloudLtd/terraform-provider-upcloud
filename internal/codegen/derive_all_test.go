package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// TestDeriveAllMap checks that a map entry keeps no_state and that parent is rejected.
func TestDeriveAllMap(t *testing.T) {
	t.Parallel()
	body := []openapi.Field{{JSONPath: "name", Kind: openapi.Scalar}}
	resp := []openapi.Field{{JSONPath: "name", Kind: openapi.Scalar}, {JSONPath: "updated_at", Kind: openapi.Scalar}}
	res := resourceEntry{Derive: deriveAllValue, Map: map[string]attributeEntry{"updated_at": {NoState: true}}}
	entries, err := deriveAll(deriveSpec{res: res, body: body, response: resp}, nil)
	if err != nil || len(entries) != 2 {
		t.Fatalf("got %d entries, %v; want 2", len(entries), err)
	}
	if e := entries[1]; e.Name != "updated_at" || !e.NoState || len(e.anchors) != 1 {
		t.Errorf("updated_at: got %+v", e)
	}
	if e := entries[0]; e.Name != "name" || e.NoState || len(e.anchors) != 2 {
		t.Errorf("name: got %+v", e)
	}
	res.Map = map[string]attributeEntry{"updated_at": {Parent: "p"}}
	if _, err := deriveAll(deriveSpec{res: res, body: body, response: resp}, nil); err == nil || !strings.Contains(err.Error(), "parent") {
		t.Errorf("map with parent: got %v", err)
	}
}
