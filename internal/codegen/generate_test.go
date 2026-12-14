package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"bytes"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	oapicodegen "github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
)

// testListFilters checks that two blocks over one v9 list split it: action sets
// the create-side constant, read_index filters the read side by position.
func testListFilters(t *testing.T, doc *openapi3.T) {
	t.Helper()
	emitWith := func(tmplAction, tmplIndex string) (string, error) {
		r := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{
			{
				Name: "template", Path: "server.storage_devices.storage_device", Block: "list", Action: tmplAction, ReadIndex: tmplIndex,
				Attributes: []AttributeConfig{{Name: "address", Path: "address"}},
			},
			{
				Name: "storage_devices", Path: "server.storage_devices.storage_device", Block: "set", Action: "attach", ReadIndex: "rest",
				Attributes: []AttributeConfig{{Name: "address", Path: "address"}},
			},
		}}
		got, err := Generate(doc, "server", r)
		return string(got), err
	}
	got, err := emitWith("clone", "first")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`br.Action = "clone"`, `br.Action = "attach"`, "if k == 0 {", "if k > 0 {"} {
		if !strings.Contains(got, want) {
			t.Errorf("emitted code lacks %s", want)
		}
	}
	if _, err := emitWith("clone", "second"); err == nil {
		t.Error("read_index second must fail")
	}
}

// testResponsePath checks that response_path reads a different response field
// and keeps the request field for create.
func testResponsePath(t *testing.T, doc *openapi3.T) {
	t.Helper()
	r := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{
		{
			Name: "template", Path: "server.storage_devices.storage_device", Block: "list", Action: "clone", ReadIndex: "first",
			Attributes: []AttributeConfig{{Name: "size", Path: "size", ResponsePath: "storage_size"}},
		},
	}}
	got, err := Generate(doc, "server", r)
	if err != nil {
		t.Fatal(err)
	}
	src := string(got)
	if !strings.Contains(src, "v.StorageSize") {
		t.Error("read side does not use storage_size")
	}
	if !strings.Contains(src, "Size: ") {
		t.Error("read side does not set Size")
	}
	if !strings.Contains(src, "e[i].Size") {
		t.Error("create side does not send size from the model")
	}
	tier := r
	tier.Attributes = []AttributeConfig{{
		Name: "template", Path: "server.storage_devices.storage_device", Block: "list", Action: "clone", ReadIndex: "first",
		Attributes: []AttributeConfig{{Name: "tier", Path: "tier", ResponsePath: "storage_tier", EmptyIfAbsent: true}},
	}}
	if got, err := Generate(doc, "server", tier); err != nil || !strings.Contains(string(got), "Tier: tfconv.EmptyIfNull(tfconv.StringFromPointer(v.StorageTier))") {
		t.Errorf("empty_if_absent must wrap the list child read: %v", err)
	}
	top := r
	top.Attributes = []AttributeConfig{{Name: "zone", Path: "server.zone", EmptyIfAbsent: true}}
	if got, err := Generate(doc, "server", top); err != nil || !strings.Contains(string(got), "m.Zone = tfconv.EmptyIfNull(m.Zone)") {
		t.Errorf("empty_if_absent must wrap the top-level read: %v", err)
	}
	top.Attributes = []AttributeConfig{{Name: "memory", Path: "server.memory_amount", EmptyIfAbsent: true}}
	if _, err := Generate(doc, "server", top); err == nil || !strings.Contains(err.Error(), "for String and Bool") {
		t.Errorf("empty_if_absent on a top-level Int64 must fail: %v", err)
	}
	tier.Attributes[0].Attributes[0].CreateOnly = true
	if _, err := Generate(doc, "server", tier); err == nil {
		t.Error("empty_if_absent on a create_only child must fail")
	}
}

// testNoComputed checks that no_computed drops Computed and fails on a read-only field.
func testNoComputed(t *testing.T, doc *openapi3.T) {
	t.Helper()
	emitWith := func(a AttributeConfig) (string, error) {
		got, err := Generate(doc, "server", ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{a}})
		return string(got), err
	}
	got, err := emitWith(AttributeConfig{Name: "metadata", Path: "server.metadata", NoComputed: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"metadata": schema.BoolAttribute{Optional: true`) || strings.Contains(got, `"metadata": schema.BoolAttribute{Optional: true, Computed`) {
		t.Error("no_computed did not drop Computed")
	}
	if _, err := emitWith(AttributeConfig{Name: "id", Path: "server.uuid", NoComputed: true}); err == nil {
		t.Error("no_computed on a response-only field must fail")
	}
	// description replaces the spec description of a top-level scalar.
	if got, err = emitWith(AttributeConfig{Name: "hostname", Path: "server.hostname", Description: "Overlay text."}); err != nil || !strings.Contains(got, "Description: \"Overlay text.\"") {
		t.Errorf("description did not replace the spec text: %v", err)
	}
}

// testCreateDefault checks that create_default sets Optional and Computed and calls the helper.
func testCreateDefault(t *testing.T, doc *openapi3.T) {
	t.Helper()
	emitWith := func(a AttributeConfig) (string, error) {
		got, err := Generate(doc, "server", ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{{Name: "hostname", Path: "server.hostname"}, a}})
		return string(got), err
	}
	got, err := emitWith(AttributeConfig{Name: "title", Path: "server.title", CreateDefault: "SetManagedTitle", CreateDefaultFrom: "hostname"})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`"title":\s+schema.StringAttribute\{Optional: true, Computed: true`).MatchString(got) {
		t.Error("create_default must make the attribute Optional and Computed")
	}
	if !strings.Contains(got, "tfconv.SetManagedTitle(&b.Server.Title, m.Title, m.Hostname)") {
		t.Error("create_default must call the helper on create")
	}
	if _, err := emitWith(AttributeConfig{Name: "title", Path: "server.title", CreateDefault: "SetManagedTitle"}); err == nil {
		t.Error("create_default without create_default_from must fail")
	}
	if _, err := emitWith(AttributeConfig{Name: "title", Path: "server.title", CreateDefault: "SetManagedTitle", CreateDefaultFrom: "hostname", NoComputed: true}); err == nil {
		t.Error("create_default with no_computed must fail")
	}
}

// testDefaultSensitive checks that default and sensitive reach the schema, and
// that a default needs a Computed attribute and a valid value.
func testDefaultSensitive(t *testing.T, doc *openapi3.T) {
	t.Helper()
	emitWith := func(a AttributeConfig) (string, error) {
		got, err := Generate(doc, "server", ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{a}})
		return string(got), err
	}
	got, err := emitWith(AttributeConfig{Name: "firewall", Path: "server.firewall", Default: new("false"), Sensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Default: tfconv.DefaultBool(false)", "Sensitive: true"} {
		if !strings.Contains(got, want) {
			t.Errorf("emitted code lacks %s", want)
		}
	}
	if got, err := emitWith(AttributeConfig{Name: "plan", Path: "server.plan", Default: new("none")}); err != nil || !strings.Contains(got, `Default: tfconv.DefaultString("none")`) {
		t.Errorf("string default: %v", err)
	}
	if _, err := emitWith(AttributeConfig{Name: "metadata", Path: "server.metadata", NoComputed: true, Default: new("false")}); err == nil {
		t.Error("default on an Optional-only attribute must fail")
	}
	if _, err := emitWith(AttributeConfig{Name: "firewall", Path: "server.firewall", Default: new("maybe")}); err == nil {
		t.Error("bool default maybe must fail")
	}
	if got, err := emitWith(AttributeConfig{Name: "plan", Path: "server.plan", Default: new("")}); err != nil || !strings.Contains(got, `Default: tfconv.DefaultString("")`) {
		t.Errorf("empty string default must be emitted: %v", err)
	}
	if _, err := emitWith(AttributeConfig{Name: "hot", Path: "server.labels", Default: new("x")}); err == nil {
		t.Error("default on an array must fail")
	}
}

// testObjectBlock checks login_user as the one-element login block. Its create
// side sends the object only when the block has an element. Its read side takes
// username and password from absolute response paths.
func testObjectBlock(t *testing.T, doc *openapi3.T) {
	t.Helper()
	login := func(block string, children []AttributeConfig) AttributeConfig {
		return AttributeConfig{Name: "login", Path: "server.login_user", Block: block, Attributes: children}
	}
	good := []AttributeConfig{
		{Name: "user", Path: "username", ResponsePath: "server.username"},
		{Name: "password", Path: "password", ResponsePath: "server.password", Sensitive: true},
	}
	emitWith := func(a AttributeConfig) (string, error) {
		got, err := Generate(doc, "server", ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{a}})
		return string(got), err
	}
	got, err := emitWith(login("list", good))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"login": schema.ListNestedBlock{`,
		"Validators: tfconv.MaxOneList()",
		"if tfconv.Known(e[0].User)",
		"m.Login = tfconv.ListFrom(ctx, ServerLoginModel{}.AttrTypes(), []ServerLoginModel{{",
		"Password: tfconv.StringFrom",
		"Login types.List",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("emitted code lacks %q", want)
		}
	}
	if _, err := emitWith(login("set", good)); err == nil {
		t.Error("an object with block set must fail")
	}
	if _, err := emitWith(login("list", []AttributeConfig{{Name: "keys", Path: "ssh_keys", ResponsePath: "server.nothing"}})); err == nil {
		t.Error("a child that is not in the spec must fail")
	}
	keys, err := emitWith(login("list", []AttributeConfig{{Name: "keys", Path: "ssh_keys.ssh_key"}}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"schema.ListAttribute{ElementType: types.StringType", "tfconv.SetStringList(ctx, ", "e[0].Keys, diags)", "types.ListType{ElemType: types.StringType}"} {
		if !strings.Contains(keys, want) {
			t.Errorf("list child lacks %q", want)
		}
	}
}

// testRelativeWriteTarget checks the Go expression of a field inside a list element: the
// element's own list is not in the path, and a second nested list is an error.
func testRelativeWriteTarget(t *testing.T, doc *openapi3.T) {
	t.Helper()
	op, err := openapi.LookupOperation(doc, "createServer")
	if err != nil {
		t.Fatal(err)
	}
	fs := FieldIndex(op.Body)
	const elem = "server.networking.interfaces.interface[]"
	for key, want := range map[string]string{
		elem + ".type":                    "&dst[i].Type",
		elem + ".ip_addresses":            "&dst[i].IpAddresses",
		elem + ".ip_addresses.ip_address": "&dst[i].IpAddresses.IpAddress",
	} {
		got, err := RelativeWriteTarget(fs, elem, fs[key], "dst[i]")
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", key, got, err, want)
		}
	}
	if _, err := RelativeWriteTarget(fs, elem, fs[elem+".ip_addresses.ip_address[].address"], "dst[i]"); err == nil {
		t.Error("a list inside a nested list must fail")
	}
}

// testNestedList checks a list inside a list element: the create loop, the read
// loop behind the parent pointer, and the rejected shapes.
func testNestedList(t *testing.T, doc *openapi3.T) {
	t.Helper()
	ifc := func(nested AttributeConfig) AttributeConfig {
		return AttributeConfig{Name: "network_interface", Path: "server.networking.interfaces.interface", Block: "list", Attributes: []AttributeConfig{
			{Name: "type", Path: "type"}, nested,
		}}
	}
	inner := []AttributeConfig{{Name: "address", Path: "address"}, {Name: "family", Path: "family"}}
	emitWith := func(a AttributeConfig) (string, error) {
		got, err := Generate(doc, "server", ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{a}})
		return string(got), err
	}
	got, err := emitWith(ifc(AttributeConfig{Name: "ip_address", Path: "ip_addresses.ip_address", Attributes: inner}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"tfconv.Elements[ServerNetworkInterfaceIpAddressModel](ctx, e[i].IpAddress, diags)",
		"tfconv.Grow(&dst[i].IpAddresses.IpAddress, len(eIpAddress))",
		"if v.IpAddresses != nil {",
		"for _, w := range v.IpAddresses.IpAddress {",
		`"ip_address": schema.ListNestedAttribute{`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("nested list lacks %q", want)
		}
	}
	// floating is returned but not sent: the nested list is read, and nothing is sent for it.
	ro, err := emitWith(ifc(AttributeConfig{Name: "ip_address", Path: "ip_addresses.ip_address", Attributes: []AttributeConfig{{Name: "floating", Path: "floating"}}}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ro, "dstIp_address") || strings.Contains(ro, "tfconv.Grow(&dst[i].IpAddresses.IpAddress") {
		t.Error("a nested list with only response children must not write a request loop")
	}
	if !strings.Contains(ro, "nestedIpAddress") {
		t.Error("the read of a response-only nested list is missing")
	}
	if _, err := emitWith(ifc(AttributeConfig{Name: "ip_address", Path: "ip_addresses.ip_address", Attributes: inner, CreateOnly: true})); err == nil {
		t.Error("an option on a nested list must fail")
	}
	if _, err := emitWith(ifc(AttributeConfig{Name: "ip_address", Path: "ip_addresses.ip_address", Attributes: inner, ReadMatch: "equal", ReadMatchOf: "template", ReadMatchKey: "storage"})); err == nil {
		t.Error("read_match on a nested list must fail")
	}
	if _, err := emitWith(ifc(AttributeConfig{Name: "ip_address", Path: "ip_addresses.ip_address", Attributes: []AttributeConfig{{Name: "address", Path: "address"}, {Name: "x", Path: "family", ResponsePath: "server.nothing"}}})); err == nil {
		t.Error("a nested child that the response does not return must fail")
	}
}

// testReadIndex checks the position split: first reads index 0, rest reads the others.
func testReadIndex(t *testing.T, doc *openapi3.T) {
	t.Helper()
	emitWith := func(idx string) (string, error) {
		got, err := Generate(doc, "server", ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{
			{
				Name: "template", Path: "server.storage_devices.storage_device", Block: "list", Action: "clone", ReadIndex: idx,
				Attributes: []AttributeConfig{{Name: "address", Path: "address"}},
			},
		}})
		return string(got), err
	}
	first, err := emitWith("first")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first, "for k, v := range") || !strings.Contains(first, "if k == 0 {") {
		t.Error("read_index first does not read index 0")
	}
	if rest, err := emitWith("rest"); err != nil || !strings.Contains(rest, "if k > 0 {") {
		t.Errorf("read_index rest does not read the others: %v", err)
	}
	if _, err := emitWith("second"); err == nil {
		t.Error("read_index second must fail")
	}
	// A request-only list has no response to split.
	reqOnly := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{
		{
			Name: "template", Path: "server.storage_devices.storage_device", Block: "list", ReadIndex: "first", CreateOnly: true,
			Attributes: []AttributeConfig{{Name: "address", Path: "address"}},
		},
	}}
	if _, err := Generate(doc, "server", reqOnly); err == nil {
		t.Error("read_index on a request-only list must fail")
	}
}

// testReadMatch checks the id match: equal picks the element whose key is the prior
// id, not_equal picks the others, and the options that conflict with it are rejected.
func testReadMatch(t *testing.T, doc *openapi3.T) {
	t.Helper()
	resource := func(template, storage AttributeConfig) ResourceConfig {
		return ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{template, storage}}
	}
	tmpl := func(match AttributeConfig) AttributeConfig {
		match.Name, match.Path, match.Block, match.Action = "template", "server.storage_devices.storage_device", "list", "clone"
		match.Attributes = []AttributeConfig{{Name: "id", Path: "storage", ResponseOnly: true}, {Name: "address", Path: "address"}}
		return match
	}
	stor := func(match AttributeConfig) AttributeConfig {
		match.Name, match.Path, match.Block, match.Action = "storage_devices", "server.storage_devices.storage_device", "set", "attach"
		match.Attributes = []AttributeConfig{{Name: "id", Path: "storage", ResponseOnly: true}, {Name: "address", Path: "address"}}
		return match
	}
	good := resource(
		tmpl(AttributeConfig{ReadMatch: "equal", ReadMatchOf: "template", ReadMatchKey: "storage"}),
		stor(AttributeConfig{ReadMatch: "not_equal", ReadMatchOf: "template", ReadMatchKey: "storage"}),
	)
	got, err := Generate(doc, "server", good)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"var matchIDTemplate string", "if matchIDTemplate != \"\" && string(v.Storage) == matchIDTemplate {", "if matchIDStorageDevices == \"\" || string(v.Storage) != matchIDStorageDevices {"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("read match lacks %q", want)
		}
	}
	bad := []ResourceConfig{
		resource(tmpl(AttributeConfig{ReadMatch: "equal", ReadMatchOf: "template", ReadMatchKey: "storage", ReadIndex: "first"}), stor(AttributeConfig{})),
		resource(tmpl(AttributeConfig{ReadMatch: "equal", ReadMatchKey: "storage"}), stor(AttributeConfig{})),
		resource(tmpl(AttributeConfig{ReadMatch: "same", ReadMatchOf: "template", ReadMatchKey: "storage"}), stor(AttributeConfig{})),
		resource(tmpl(AttributeConfig{ReadMatch: "equal", ReadMatchOf: "template", ReadMatchKey: "nothing"}), stor(AttributeConfig{})),
	}
	for i, r := range bad {
		if _, err := Generate(doc, "server", r); err == nil {
			t.Errorf("bad read match %d must fail", i)
		}
	}
}

// testPlanModifiers checks that plan_modifiers reach the schema and that bad names fail.
// schema_version reaches the schema as Version.
func testPlanModifiers(t *testing.T, doc *openapi3.T) {
	t.Helper()
	emitWith := func(r ResourceConfig) (string, error) {
		got, err := Generate(doc, "server", r)
		return string(got), err
	}
	base := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", SchemaVersion: 2, Description: "A \"cloud\" server."}
	r := base
	r.Attributes = []AttributeConfig{{Name: "zone", Path: "server.zone", PlanModifiers: []string{"state", "replace"}}}
	got, err := emitWith(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "PlanModifiers: tfconv.PlanString(tfconv.StateForUnknown, tfconv.RequiresReplace)") {
		t.Error("plan_modifiers must reach the schema")
	}
	if !strings.Contains(got, "schema.Schema{Version: 2, ") {
		t.Error("schema_version must reach the schema")
	}
	if !strings.Contains(got, `Description: "A \"cloud\" server.", `) {
		t.Error("description must reach the schema, quoted")
	}
	r.Attributes = []AttributeConfig{{Name: "zone", Path: "server.zone", PlanModifiers: []string{"bogus"}}}
	if _, err := emitWith(r); err == nil {
		t.Error("an unknown plan modifier must fail")
	}
	r.Attributes = []AttributeConfig{{Name: "cpu", Path: "server.core_number", PlanModifiers: []string{"state"}}}
	if got, err := emitWith(r); err != nil || !strings.Contains(got, "PlanModifiers: tfconv.PlanInt64(tfconv.StateForUnknown)") {
		t.Errorf("plan_modifiers must reach an Int64 attribute: %v", err)
	}
	r.Attributes = []AttributeConfig{{Name: "cpu", Path: "server.core_number", PlanModifiers: []string{"nonnull_state"}}}
	if got, err := emitWith(r); err != nil || !strings.Contains(got, "PlanModifiers: tfconv.PlanInt64(tfconv.NonNullStateForUnknown)") {
		t.Errorf("nonnull_state must reach the schema: %v", err)
	}
}

// testUpdate checks that an update-only field gets a To<Update> conversion, not a create one,
// and that it is Optional and Computed.
func testUpdate(t *testing.T, doc *openapi3.T) {
	t.Helper()
	got, err := Generate(doc, "server", ResourceConfig{
		Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Update: "modifyServer",
		Attributes: []AttributeConfig{{Name: "firewall_private", Path: "server.firewall_private", PlanModifiers: []string{"state"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if !strings.Contains(s, "func BuildUpdateServerRequest(") || !strings.Contains(s, "tfconv.SetOnOffPointer(&b.Server.FirewallPrivate, m.FirewallPrivate)") {
		t.Error("the update must convert the field in To<Update>")
	}
	if _, create, ok := strings.Cut(s, "func BuildCreateServerRequest("); ok {
		if body, _, _ := strings.Cut(create, "\nfunc "); strings.Contains(body, "FirewallPrivate") {
			t.Error("an update-only field must not be sent on create")
		}
	}
	if !strings.Contains(s, `"firewall_private": schema.BoolAttribute{Optional: true, Computed: true`) {
		t.Error("an update-only field must be Optional and Computed")
	}
	list := ResourceConfig{
		Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Update: "modifyServer",
		Attributes: []AttributeConfig{{Name: "labels", Path: "server.labels.label", Attributes: []AttributeConfig{{Name: "key", Path: "key"}, {Name: "value", Path: "value"}}}},
	}
	got, err = Generate(doc, "server", list)
	if err != nil {
		t.Fatalf("a list in the update must emit: %v", err)
	}
	if !strings.Contains(string(got), "if tfconv.Known(m.Labels) && !m.Labels.Equal(prior.Labels) {") {
		t.Error("a list in the update must convert only when it changed")
	}
	list.Attributes[0].NoUpdate = true
	got, err = Generate(doc, "server", list)
	if err != nil {
		t.Fatalf("no_update must leave the list out of the update: %v", err)
	}
	if strings.Contains(string(got), "!m.Labels.Equal(prior.Labels)") {
		t.Error("no_update must leave the list out of the update")
	}
}

// addResponseBackupRule adds backup_rule, an object with three scalars, to the storage devices of the
// getServer response, as a test double for a response that returns the object.
func addResponseBackupRule(doc *openapi3.T) error {
	var op *openapi3.Operation
	for _, item := range doc.Paths.Map() {
		for _, o := range item.Operations() {
			if oapicodegen.SchemaNameToTypeName(o.OperationID) == oapicodegen.SchemaNameToTypeName("getServer") {
				op = o
			}
		}
	}
	if op == nil {
		return errors.New("getServer not found")
	}
	resp := doc.Components.Schemas
	server := op.Responses.Value("200").Value.Content.Get("application/json").Schema.Value.Properties["server"]
	srv := server.Value
	if srv == nil && server.Ref != "" {
		srv = resp[strings.TrimPrefix(server.Ref, "#/components/schemas/")].Value
	}
	devices := srv.Properties["storage_devices"].Value.Properties["storage_device"].Value
	item := devices.Items.Value
	str := func() *openapi3.SchemaRef { return openapi3.NewSchemaRef("", openapi3.NewStringSchema()) }
	item.Properties["backup_rule"] = openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"object"}, Properties: openapi3.Schemas{
		"interval": str(), "retention": openapi3.NewSchemaRef("", openapi3.NewIntegerSchema()), "time": str(),
	}})
	return nil
}

// testObjectRead checks that a list element's object is read from the response, guarded by a nil check.
func testObjectRead(t *testing.T, doc *openapi3.T) {
	t.Helper()
	res := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{{
		Name: "template", Path: "server.storage_devices.storage_device", Block: "list",
		Attributes: []AttributeConfig{{Name: "backup_rule", Path: "backup_rule", Block: "list", Attributes: []AttributeConfig{{Name: "interval", Path: "interval"}}}},
	}}}
	got, err := Generate(doc, "server", res)
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	for _, want := range []string{"if v.BackupRule != nil {", "w := v.BackupRule", "BackupRule: tfconv.ListFrom("} {
		if !strings.Contains(s, want) {
			t.Errorf("the read of a nested object must contain %q", want)
		}
	}
}

// testProviderOnly checks that an attribute without an API field is a schema attribute and a model field,
// that the create does not send it, and that a read keeps the prior value.
func testProviderOnly(t *testing.T, doc *openapi3.T) {
	t.Helper()
	res := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{{
		Name: "template", Path: "server.storage_devices.storage_device", Block: "list",
		Attributes: []AttributeConfig{
			{Name: "address", Path: "address"},
			{Name: "address_position", ProviderOnly: true, Type: "String"},
		},
	}}}
	got, err := Generate(doc, "server", res)
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	for _, want := range []string{
		"AddressPosition types.String `tfsdk:\"address_position\"`",
		"\"address_position\": schema.StringAttribute{Optional: true, Computed: true}",
		"AddressPosition: pv.AddressPosition",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("a provider-only attribute must contain %q", want)
		}
	}
	if strings.Contains(s, "&dst[i].AddressPosition") || strings.Contains(s, "e[i].AddressPosition") {
		t.Error("a provider-only attribute must not be sent in the create request")
	}
	bad := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{
		{Name: "x", ProviderOnly: true, Type: "Float"},
	}}
	if _, err := Generate(doc, "server", bad); err == nil {
		t.Error("a provider-only attribute needs a known type")
	}
}

// testStorageAddress checks that the bus and the position join into the request address, and that the
// response address splits back into both.
func testStorageAddress(t *testing.T, doc *openapi3.T) {
	t.Helper()
	tmpl := func(children ...AttributeConfig) ResourceConfig {
		return ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{{
			Name: "template", Path: "server.storage_devices.storage_device", Block: "list", Attributes: children,
		}}}
	}
	addr := AttributeConfig{Name: "address", Path: "address", Codec: "storage_address", Position: "address_position"}
	pos := AttributeConfig{Name: "address_position", ProviderOnly: true, Type: "String"}
	got, err := Generate(doc, "server", tmpl(addr, pos))
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	for _, want := range []string{
		"tfconv.SetStorageAddressPointer(&dst[i].Address, e[i].Address, e[i].AddressPosition)",
		"Address: tfconv.StorageBus(&v.Address)",
		"AddressPosition: tfconv.StoragePosition(&v.Address)",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the storage address must contain %q", want)
		}
	}
	if _, err := Generate(doc, "server", tmpl(addr)); err == nil {
		t.Error("storage_address without its position sibling must fail")
	}
}

// testFirstOf checks that a first_of group of response-only fields emits without a request list,
// and that a first_of group with a request field needs its list in the request.
func testFirstOf(t *testing.T, doc *openapi3.T) {
	t.Helper()
	iface := func(children ...AttributeConfig) AttributeConfig {
		return AttributeConfig{Name: "network_interface", Path: "server.networking.interfaces.interface", Block: "list", Attributes: children}
	}
	res := func(a AttributeConfig) ResourceConfig {
		return ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Attributes: []AttributeConfig{a}}
	}
	floating := AttributeConfig{Name: "ip_address_floating", Path: "floating", FirstOf: "ip_addresses.ip_address"}
	if _, err := Generate(doc, "server", res(iface(floating))); err != nil {
		t.Errorf("a response-only first_of group needs no request list: %v", err)
	}
	bad := AttributeConfig{Name: "ip_address", Path: "address", FirstOf: "ip_addresses.nothing"}
	if _, err := Generate(doc, "server", res(iface(bad))); err == nil {
		t.Error("a first_of list that the request lacks must fail")
	}
}

// TestGenerate loads the spec once and resolves resources sequentially.
// oapi-codegen keeps naming state in package globals.
//
//nolint:paralleltest // Resolution must stay sequential because oapi-codegen shares naming state.
func TestGenerate(t *testing.T) {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/UpCloudLtd/upcloud-go-api/v9").Output()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi.Load(strings.TrimSpace(string(dir)))
	if err != nil {
		t.Fatal(err)
	}
	// Before the checks start, so they only read the doc: the v9 response has no object in a
	// storage device, so one is added to test the read of a nested object.
	if err := addResponseBackupRule(doc); err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name string
		fn   func(*testing.T, *openapi3.T)
	}{
		{"TestListFilters", testListFilters},
		{"TestResponsePath", testResponsePath},
		{"TestNoComputed", testNoComputed},
		{"TestCreateDefault", testCreateDefault},
		{"TestPlanModifiers", testPlanModifiers},
		{"TestUpdate", testUpdate},
		{"TestFirstOf", testFirstOf},
		{"TestObjectRead", testObjectRead},
		{"TestProviderOnly", testProviderOnly},
		{"TestProviderOnlyUpdate", testProviderOnlyUpdate},
		{"TestStorageAddress", testStorageAddress},
		{"TestDefaultSensitive", testDefaultSensitive},
		{"TestObjectBlock", testObjectBlock},
		{"TestRelLvalue", testRelativeWriteTarget},
		{"TestNestedList", testNestedList},
		{"TestReadIndex", testReadIndex},
		{"TestReadMatch", testReadMatch},
		{"TestNoDelete", testNoDelete},
		{"TestResolutionErrors", testResolutionErrors},
		{"TestLifecycle", testLifecycle},
		{"TestIDFrom", testIDFrom},
		{"TestReplace", testReplace},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			c.fn(t, doc)
		})
	}
}

// testNoDelete checks that a resource without delete has no delete function. It also checks that
// a request list whose items are allOf one $ref gets the item fields, as in updateFirewallRules.
func testNoDelete(t *testing.T, doc *openapi3.T) {
	t.Helper()
	res := ResourceConfig{Name: "firewall_rules", Create: "updateFirewallRules", Read: "listFirewallRules", Attributes: []AttributeConfig{{
		Name: "firewall_rule", Path: "firewall_rules.firewall_rule", Block: "list",
		Attributes: []AttributeConfig{{Name: "action", Path: "action"}, {Name: "direction", Path: "direction"}},
	}}}
	got, err := Generate(doc, "firewall", res)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte("func BuildReplaceFirewallRulesRequest(")) {
		t.Error("a PUT mapping must name its shared replacement request accurately")
	}
	if bytes.Contains(got, []byte("func Delete")) {
		t.Error("a resource without delete must have no Delete function")
	}
	if !bytes.Contains(got, []byte("tfconv.SetString(&dst[i].Action, e[i].Action)")) {
		t.Errorf("the allOf list item must map action:\n%s", got)
	}
}

// testProviderOnlyUpdate checks that a provider-only child of an updated list is not an error.
func testProviderOnlyUpdate(t *testing.T, doc *openapi3.T) {
	t.Helper()
	res := ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Delete: "deleteServer", Update: "modifyServer", Attributes: []AttributeConfig{{
		Name: "labels", Path: "server.labels.label", Block: "",
		Attributes: []AttributeConfig{{Name: "key", Path: "key"}, {Name: "value", Path: "value"}, {Name: "local", ProviderOnly: true, Type: "String"}},
	}}}
	if _, err := Generate(doc, "server", res); err != nil {
		t.Fatalf("a provider-only child must not block an update: %v", err)
	}
}
