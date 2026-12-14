package openapi

import (
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func terraformDoc() *openapi3.T {
	item := &openapi3.Schema{Properties: openapi3.Schemas{"c": openapi3.NewStringSchema().NewRef()}}
	a := &openapi3.Schema{Properties: openapi3.Schemas{
		"b":    openapi3.NewStringSchema().NewRef(),
		"list": (&openapi3.Schema{Type: &openapi3.Types{"array"}, Items: item.NewRef()}).NewRef(),
	}}
	all := &openapi3.Schema{AllOf: openapi3.SchemaRefs{a.NewRef()}}
	doc := &openapi3.T{Components: &openapi3.Components{Schemas: openapi3.Schemas{"a": a.NewRef(), "all": all.NewRef()}}, Paths: openapi3.NewPaths()}
	doc.Paths.Set("/x", &openapi3.PathItem{Post: &openapi3.Operation{OperationID: "createX"}})
	return doc
}

func TestApplyTerraformAction(t *testing.T) {
	t.Parallel()
	doc := terraformDoc()
	entry := func(name string) map[string]any {
		return map[string]any{TerraformKey: map[string]any{"x": []any{map[string]any{"name": name}}}}
	}
	for _, a := range []OverlayAction{
		{Target: "$.components.schemas.a.properties.b", Update: entry("one")},
		{Target: "$.components.schemas.a.properties.b", Update: entry("two")},
	} {
		if err := applyTerraformAction(doc, a); err != nil {
			t.Fatal(err)
		}
	}
	byResource, _ := doc.Components.Schemas["a"].Value.Properties["b"].Extensions[TerraformKey].(map[string]any)
	got, _ := byResource["x"].([]any)
	if len(got) != 2 {
		t.Errorf("two actions on one property must join their lists, got %v", got)
	}
	if doc.Components.Schemas["a"].Value.Properties["b"].Value.Extensions[TerraformKey] != nil {
		t.Error("the entry must be on the property SchemaRef, not on its schema")
	}
	for _, c := range []struct {
		a    OverlayAction
		want string
	}{
		{OverlayAction{Target: "$.components.schemas.a.properties.b", Update: map[string]any{"x-other": 1}}, "unknown key"},
		{OverlayAction{Target: "$.paths['/x'].post", Update: map[string]any{"x-terraform-resource": map[string]any{"name": "x"}}}, "unknown key"},
		{OverlayAction{Target: "$.components.schemas.a.properties.b", Update: map[string]any{TerraformKey: map[string]any{"x": "no list"}}}, "must be a list"},
	} {
		if err := applyTerraformAction(doc, c.a); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: error %v, want %q", c.a.Target, c.a.Update, err, c.want)
		}
	}
}

func TestSchemaRefTarget(t *testing.T) {
	t.Parallel()
	doc := terraformDoc()
	for _, ok := range []string{
		"$.components.schemas.a.properties.list.items.properties.c",
		"$.components.schemas.all.properties.b", // found in the allOf member
	} {
		if _, err := SchemaRefTarget(doc, ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"$.paths.x",
		"$.components.schemas.nope",
		"$.components.schemas.a.properties",
		"$.components.schemas.a.properties.b.items",
		"$.components.schemas.a.properties.nope",
		"$.components.schemas.a.properties.list.items",
		"$.components.schemas.a.properties.b.properties",
	} {
		if _, err := SchemaRefTarget(doc, bad); err == nil {
			t.Errorf("SchemaRefTarget(%s) must fail", bad)
		}
	}
}

// TestWalkWrapperFormat checks that a property keeps the format of an allOf wrapper around one $ref.
func TestWalkWrapperFormat(t *testing.T) {
	t.Parallel()
	target := openapi3.NewStringSchema()
	target.Format = "email"
	wrapper := &openapi3.Schema{Format: "password", AllOf: openapi3.SchemaRefs{target.NewRef()}}
	obj := &openapi3.Schema{Type: &openapi3.Types{"object"}, Properties: openapi3.Schemas{"p": wrapper.NewRef()}}
	fields, err := walk(obj.NewRef(), "", "X")
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 1 || fields[0].Format != "password" {
		t.Fatalf("fields = %+v, want p with format password", fields)
	}
}

func TestStringEnum(t *testing.T) {
	t.Parallel()
	yesNo := &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"yes", "no"}}
	mixed := &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"yes", "no", nil}}
	integer := &openapi3.Schema{Type: &openapi3.Types{"integer"}, Enum: []any{"yes", "no"}}
	wrapper := &openapi3.Schema{AllOf: openapi3.SchemaRefs{yesNo.NewRef()}}
	for _, c := range []struct {
		name string
		s    *openapi3.Schema
		prop *openapi3.SchemaRef
		want []string
	}{
		{"yes no", yesNo, yesNo.NewRef(), []string{"yes", "no"}},
		{"null value", mixed, nil, nil},
		{"integer type", integer, nil, nil},
		{"allOf wrapper", yesNo, wrapper.NewRef(), nil},
		{"no enum", openapi3.NewStringSchema(), nil, nil},
	} {
		if got := stringEnum(c.s, c.prop); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
