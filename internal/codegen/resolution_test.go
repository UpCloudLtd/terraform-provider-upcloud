package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/getkin/kin-openapi/openapi3"
)

func testResolutionErrors(t *testing.T, doc *openapi3.T) {
	t.Helper()
	for _, test := range []struct {
		name       string
		attributes []AttributeConfig
		want       string
	}{
		{"missing field", []AttributeConfig{{Name: "hostname", Path: "server.missing"}}, "server.missing"},
		{"list without children", []AttributeConfig{{Name: "storage", Path: "server.storage_devices.storage_device", Block: "list"}}, "needs child attributes"},
		{"unknown codec", []AttributeConfig{{Name: "hostname", Path: "server.hostname", Codec: "typo"}}, "unknown codec"},
		{"default source type", []AttributeConfig{
			{Name: "firewall", Path: "server.firewall"},
			{Name: "title", Path: "server.title", CreateDefault: "SetManagedTitle", CreateDefaultFrom: "firewall"},
		}, "must name a String"},
		{"match id type", []AttributeConfig{{
			Name: "template", Path: "server.storage_devices.storage_device", Block: "list", ReadMatch: "equal", ReadMatchOf: "template", ReadMatchKey: "storage",
			Attributes: []AttributeConfig{{Name: "id", ProviderOnly: true, Type: "Bool"}},
		}}, "needs a String id"},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Attributes: test.attributes}
			binding, err := Resolve(doc, "server", config)
			if binding != nil || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("binding = %v, error = %v, want %q", binding, err, test.want)
			}
		})
	}
}

func TestUnknownSDKCodec(t *testing.T) {
	t.Parallel()
	_, err := CodecFor(openapi.Field{JSONPath: "server.hostname", Kind: openapi.Scalar, Type: "string", Codec: "typo"})
	if err == nil || !strings.Contains(err.Error(), "unknown SDK codec") {
		t.Fatalf("unknown SDK codec error = %v", err)
	}
}

func TestDefaultFlags(t *testing.T) {
	t.Parallel()
	d := "x"
	for _, c := range []struct {
		name, flags, want string
		a                 AttributeConfig
	}{
		{"optional", "Optional: true", optionalComputed, AttributeConfig{Default: &d}},
		{"computed", "Computed: true", "Computed: true", AttributeConfig{Default: &d}},
		{"required", requiredFlags, requiredFlags, AttributeConfig{Default: &d}},
		{"no default", "Optional: true", "Optional: true", AttributeConfig{}},
		{"computed override", requiredFlags, requiredFlags, AttributeConfig{Default: &d, Computed: true}},
		{"required: true", "Optional: true", "Optional: true", AttributeConfig{Default: &d, Required: true, Computed: true}},
	} {
		if got, err := defaultFlags(c.a, c.flags); err != nil || got != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, c.want)
		}
	}
	if _, err := defaultFlags(AttributeConfig{Default: &d, Computed: true}, "Optional: true"); err == nil {
		t.Error("redundant computed: defaultFlags must fail")
	}
	// Through attrFlags: computed: true still overrides required: true.
	g := &resolver{body: map[string]openapi.Field{"s": {}, "s.o": {}}}
	a := AttributeConfig{Path: "s.o", Default: &d, Required: true, Computed: true}
	if got, err := g.attrFlags(a, "", openapi.Field{}, presence{body: true}); err != nil || got != optionalComputed {
		t.Errorf("required and computed with a default: got %q, %v", got, err)
	}
	a = AttributeConfig{Path: "s.o", Default: &d}
	if got, err := g.attrFlags(a, "", openapi.Field{}, presence{body: true}); err != nil || got != optionalComputed {
		t.Errorf("default on Optional: got %q, %v", got, err)
	}
}

func TestCodecByShape(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		f    openapi.Field
		want string
	}{
		{"yes no", openapi.Field{Kind: openapi.Scalar, Type: "string", Enum: []string{"yes", "no"}}, "YesNo"},
		{"on off", openapi.Field{Kind: openapi.Scalar, Type: "string", Enum: []string{"off", "on"}}, "OnOff"},
		{"other enum", openapi.Field{Kind: openapi.Scalar, Type: "string", Enum: []string{"yes", "no", "maybe"}}, "String"},
		{"integer enum", openapi.Field{Kind: openapi.Scalar, Type: "integer", Enum: []string{"yes", "no"}}, "Int"},
		{"union", openapi.Field{Kind: openapi.Union}, "UnionString"},
		{"boolean", openapi.Field{Kind: openapi.Scalar, Type: "boolean"}, "Bool"},
		{"x-codec wins", openapi.Field{Kind: openapi.Scalar, Type: "string", Enum: []string{"yes", "no"}, Codec: "onoff"}, "OnOff"},
	} {
		got, err := CodecFor(c.f)
		if err != nil || got.Name != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.name, got.Name, err, c.want)
		}
	}
}
