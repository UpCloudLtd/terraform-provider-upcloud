package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// namedChecks returns plain check names as validators.
func namedChecks(names ...string) []ValidatorConfig {
	out := make([]ValidatorConfig, len(names))
	for i, n := range names {
		out[i] = ValidatorConfig{Name: n}
	}
	return out
}

// testLifecycle checks the lifecycle, read_when and validators options and their errors. The router golden file covers the output.
func testLifecycle(t *testing.T, doc *openapi3.T) {
	t.Helper()
	// route returns the router with the static_route block c. The block has one child: route, with checks.
	route := func(c AttributeConfig, checks ...string) ResourceConfig {
		c.Name, c.Path, c.Block = "static_route", "router.static_routes", "set"
		c.Attributes = []AttributeConfig{{Name: "route", Path: "route", Validators: namedChecks(checks...)}}
		return ResourceConfig{
			Name: "router", Create: "createRouter", Read: "getRouter", Update: "modifyRouter", Delete: "deleteRouter",
			Attributes: []AttributeConfig{{Name: "id", Path: "router.uuid", ResponseOnly: true}, c},
		}
	}
	ok := route(AttributeConfig{ReadWhen: map[string]string{"type": "user"}}, "cidr")
	ok.Lifecycle = lifecycleDefault
	got, err := Generate(doc, "router", ok)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`if string(v.Type) == "user" {`, "func NewResource() resource.Resource {", "m.Id = tfconv.UUIDFrom(r.JSON201.Router.Uuid)",
		`"route": schema.StringAttribute{Required: true, Validators: tfconv.ValidString(tfconv.CIDR)`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for name, res := range map[string]ResourceConfig{
		"unknown lifecycle": func() ResourceConfig { r := ok; r.Lifecycle = "custom"; return r }(),
		"no update":         func() ResourceConfig { r := ok; r.Update = ""; return r }(),
		"no id":             func() ResourceConfig { r := ok; r.Attributes = r.Attributes[1:]; return r }(),
		"read_when missing": route(AttributeConfig{ReadWhen: map[string]string{"missing": "x"}}),
		"read_when union":   route(AttributeConfig{ReadWhen: map[string]string{"nexthop": "x"}}),
		"validator name":    route(AttributeConfig{}, "email"),
		"validator on list": route(AttributeConfig{Validators: namedChecks("cidr")}),
		"read_when other":   route(AttributeConfig{ReadWhen: map[string]string{"type": "user"}, ReadIndex: "first"}),
		// Kinds that emit no flags of their own must reject validators, not drop them.
		"validator in a plain set": func() ResourceConfig {
			r := route(AttributeConfig{})
			r.Attributes[1].Path, r.Attributes[1].Block, r.Attributes[1].Type, r.Attributes[1].ResponseOnly = "router.static_routes", "", "Set", true
			r.Attributes[1].Attributes[0].ResponseOnly, r.Attributes[1].Attributes[0].Validators = true, namedChecks("cidr")
			return r
		}(),
		"validator on a plucked list": func() ResourceConfig {
			r := route(AttributeConfig{})
			// The default text must not count as a validator call.
			text := "tfconv.ValidString(tfconv.CIDR)"
			r.Attributes = append(r.Attributes,
				AttributeConfig{Name: "attached_networks", Path: "router.attached_networks.network[].uuid", Validators: namedChecks("cidr")},
				AttributeConfig{Name: "note", ProviderOnly: true, Type: "String", Default: &text})
			return r
		}(),
	} {
		_, err := Generate(doc, "router", res)
		switch {
		case err == nil:
			t.Errorf("%s: want an error", name)
		case strings.HasPrefix(name, "validator in") || strings.HasPrefix(name, "validator on a"):
			if !strings.Contains(err.Error(), "but 0 emit them") {
				t.Errorf("%s: want the validator count error, got %v", name, err)
			}
		}
	}
	// The string check: storage passes, storage_size is a non-pointer int and fails.
	disks := func(when map[string]string) ResourceConfig {
		return ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Attributes: []AttributeConfig{{
			Name: "storage_devices", Path: "server.storage_devices.storage_device", Block: "set", ReadWhen: when,
			Attributes: []AttributeConfig{{Name: "storage", Path: "storage"}},
		}}}
	}
	if _, err := Generate(doc, "server", disks(map[string]string{"storage": "x"})); err != nil {
		t.Errorf("read_when on a string field: %v", err)
	}
	if _, err := Generate(doc, "server", disks(map[string]string{"storage_size": "10"})); err == nil {
		t.Error("read_when on an int field must fail")
	}
	sized := disks(nil)
	sized.Attributes[0].Action = "clone"
	sized.Attributes[0].Attributes = []AttributeConfig{{Name: "size", Path: "size", Validators: namedChecks("cidr")}}
	if _, err := Generate(doc, "server", sized); err == nil || !strings.Contains(err.Error(), "validators is for String") {
		t.Errorf("validators on an int field must fail: %v", err)
	}
}
