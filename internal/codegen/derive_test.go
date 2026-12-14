package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"go.yaml.in/yaml/v3"
)

func TestPlace(t *testing.T) {
	t.Parallel()
	entry := func(a AttributeConfig, anchors ...anchor) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: a}, anchors: anchors}
	}
	for _, c := range []struct {
		name   string
		e      *anchoredEntry
		parent string
		want   AttributeConfig
	}{
		{"top", entry(AttributeConfig{}, anchor{"s.a", true}), "", AttributeConfig{Path: "s.a"}},
		{"list child", entry(AttributeConfig{}, anchor{"s.l[].a.b", true}), "s.l", AttributeConfig{Path: "a.b"}},
		{"object child", entry(AttributeConfig{}, anchor{"s.o.a", true}), "s.o", AttributeConfig{Path: "a"}},
		{"first_of", entry(AttributeConfig{}, anchor{"s.l[].i.x[].a", true}), "s.l", AttributeConfig{Path: "a", FirstOf: "i.x"}},
		{"body and response", entry(AttributeConfig{}, anchor{"s.o.a", true}, anchor{"s.o.a", false}), "s.o", AttributeConfig{Path: "a"}},
		{"body_path", entry(AttributeConfig{}, anchor{"s.p", true}), "s.o", AttributeConfig{Path: "p", BodyPath: "s.p"}},
		{"response_path", entry(AttributeConfig{}, anchor{"s.p", false}), "s.o", AttributeConfig{Path: "p", ResponsePath: "s.p"}},
	} {
		if err := c.e.place(c.parent); err != nil || !reflect.DeepEqual(c.e.AttributeConfig, c.want) {
			t.Errorf("%s: got %+v, %v, want %+v", c.name, c.e.AttributeConfig, err, c.want)
		}
	}
	for _, c := range []struct {
		name   string
		e      *anchoredEntry
		parent string
	}{
		{"path set", entry(AttributeConfig{Path: "a"}, anchor{"s.a", true}), ""},
		{"top level in a list", entry(AttributeConfig{}, anchor{"s.l[].a", true}), ""},
		{"two lists", entry(AttributeConfig{}, anchor{"s.l[].x[].y[].a", true}), "s.l"},
		{"first_of set", entry(AttributeConfig{FirstOf: "x"}, anchor{"s.l[].x[].a", true}), "s.l"},
		{"one anchor outside", entry(AttributeConfig{}, anchor{"t.a", true}, anchor{"s.o.a", false}), "s.o"},
		{"outside with response_path", entry(AttributeConfig{ResponsePath: "r"}, anchor{"s.p", true}), "s.o"},
	} {
		if err := c.e.place(c.parent); err == nil {
			t.Errorf("%s: place must fail", c.name)
		}
	}
}

func TestBuildTree(t *testing.T) {
	t.Parallel()
	entry := func(parent, name, path string) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: AttributeConfig{Name: name}, Parent: parent}, anchors: []anchor{{path, true}}}
	}
	// The child comes first: the parent must still be placed before it.
	got, err := buildTree([]*anchoredEntry{entry("b", "c", "s.l[].c"), entry("", "b", "s.l")})
	if err != nil {
		t.Fatal(err)
	}
	want := []AttributeConfig{{Name: "b", Path: "s.l", Attributes: []AttributeConfig{{Name: "c", Path: "c"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if _, err := buildTree([]*anchoredEntry{entry("nope", "c", "s.c")}); err == nil {
		t.Error("an unknown parent must fail")
	}
}

func TestCollectEntries(t *testing.T) {
	t.Parallel()
	field := func(path string, entries ...map[string]any) openapi.Field {
		list := make([]any, len(entries))
		for i, e := range entries {
			list[i] = e
		}
		return openapi.Field{JSONPath: path, Terraform: map[string]any{"r": list, "other": []any{}}}
	}
	a := map[string]any{"name": "a"}
	got, err := collectEntries("r", []openapi.Field{field("s.a", a), {JSONPath: "s.none"}}, []openapi.Field{field("s.a", a)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0].anchors, []anchor{{"s.a", true}, {"s.a", false}}) {
		t.Errorf("one entry in the body and the response must give one entry with two anchors, got %+v", got)
	}
	differ := map[string]any{"name": "a", "sensitive": true}
	if _, err := collectEntries("r", []openapi.Field{field("s.a", a), field("s.b", differ)}, nil); err == nil {
		t.Error("two different entries with one name must fail")
	}
	if _, err := collectEntries("r", []openapi.Field{field("s.a", a), field("s.b", a)}, nil); err == nil {
		t.Error("one entry on two properties of one operation must fail")
	}
	if _, err := collectEntries("r", []openapi.Field{field("s.a", map[string]any{"name": "a", "typo": 1})}, nil); err == nil {
		t.Error("an unknown key must fail")
	}
	typoIn := map[string]any{"name": "a", "element_update": map[string]any{"operation": "op", "path": "p", "typo": true}}
	if _, err := collectEntries("r", []openapi.Field{field("s.a", typoIn)}, nil); err == nil {
		t.Error("an unknown key in element_update must fail")
	}
	typoNested := map[string]any{"name": "a", "collection": map[string]any{"typo": true}}
	if _, err := collectEntries("r", []openapi.Field{field("s.a", typoNested)}, nil); err == nil {
		t.Error("an unknown key in a nested struct must fail")
	}
}

// TestCanonicalEntry checks that two entries with the same values compare equal, whatever their source positions.
func TestCanonicalEntry(t *testing.T) {
	t.Parallel()
	mk := func(line int) attributeEntry {
		n := yaml.Node{Kind: yaml.MappingNode, Line: line, Column: 3, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "network", Line: line}, {Kind: yaml.ScalarNode, Value: "n", Line: line}}}
		var e attributeEntry
		e.Name, e.Ext = "a", map[string]yaml.Node{"address_in_subnet": n}
		return e
	}
	if !reflect.DeepEqual(canonicalEntry(mk(2)), canonicalEntry(mk(9))) {
		t.Error("the same value at two positions must compare equal")
	}
}

func TestInferReplace(t *testing.T) {
	t.Parallel()
	entry := func(parent string, a AttributeConfig, at anchor) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: a, Parent: parent}, anchors: []anchor{at}}
	}
	body := []openapi.Field{
		{JSONPath: "s.c", Kind: openapi.Scalar},
		{JSONPath: "s.u", Kind: openapi.Scalar},
		{JSONPath: "s.n", Kind: openapi.Union},
		{JSONPath: "s.l", Kind: openapi.Array},
	}
	update := []openapi.Field{{JSONPath: "s.u"}}
	at := func(path string) anchor { return anchor{path, true} }
	for _, c := range []struct {
		name string
		e    *anchoredEntry
		want []string
	}{
		{"create only", entry("", AttributeConfig{PlanModifiers: []string{"state"}}, at("s.c")), []string{"state", "replace"}},
		{"union", entry("", AttributeConfig{}, at("s.n")), []string{"replace"}},
		// The annotation is on the response property, but the create body has the path.
		{"response anchor", entry("", AttributeConfig{}, anchor{"s.c", false}), []string{"replace"}},
		{"no_update", entry("", AttributeConfig{NoUpdate: true}, at("s.u")), []string{"replace"}},
		{"updated", entry("", AttributeConfig{}, at("s.u")), nil},
		{"response only path", entry("", AttributeConfig{}, anchor{"s.r", false}), nil},
		{"response_only", entry("", AttributeConfig{ResponseOnly: true}, at("s.c")), nil},
		{"array", entry("", AttributeConfig{}, at("s.l")), nil},
		{"codec", entry("", AttributeConfig{Codec: "simple_backup"}, at("s.c")), nil},
		{"write_only", entry("", AttributeConfig{WriteOnly: true}, at("s.c")), nil},
		{"child", entry("p", AttributeConfig{}, at("s.c")), nil},
	} {
		if err := inferReplace([]*anchoredEntry{c.e}, body, update); err != nil || !reflect.DeepEqual(c.e.PlanModifiers, c.want) {
			t.Errorf("%s: got %v, %v, want %v", c.name, c.e.PlanModifiers, err, c.want)
		}
	}
	for _, c := range []struct {
		name string
		e    *anchoredEntry
	}{
		{"explicit replace", entry("", AttributeConfig{PlanModifiers: []string{"replace"}}, at("s.c"))},
	} {
		if err := inferReplace([]*anchoredEntry{c.e}, body, update); err == nil {
			t.Errorf("%s: inferReplace must fail", c.name)
		}
	}
}

func TestInferChildReplace(t *testing.T) {
	t.Parallel()
	body := []openapi.Field{
		{JSONPath: "s.l", Kind: openapi.Array},
		{JSONPath: "s.l[].c", Kind: openapi.Scalar},
		{JSONPath: "s.l[].u", Kind: openapi.Scalar},
		{JSONPath: "s.l[].k", Kind: openapi.Union},
		{JSONPath: "s.l[].o", Kind: openapi.Object},
		{JSONPath: "s.c", Kind: openapi.Scalar},
		{JSONPath: "s.l[].n[].v", Kind: openapi.Scalar},
	}
	updates := map[string][]openapi.Field{"mod": {{JSONPath: "e", Kind: openapi.Object}, {JSONPath: "e.u"}}}
	block := func(u *elementUpdate) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: AttributeConfig{Name: "b", Block: blockList}, ElementUpdate: u}, anchors: []anchor{{"s.l", true}}}
	}
	child := func(a AttributeConfig, at anchor) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: a, Parent: "b"}, anchors: []anchor{at}}
	}
	run := func(u *elementUpdate, c *anchoredEntry) error {
		entries := []*anchoredEntry{block(u), c}
		if err := placeEntries(entries); err != nil {
			return err
		}
		return inferChildReplace(entries, body, updates)
	}
	upd := &elementUpdate{Operation: "mod", Path: "e"}
	for _, c := range []struct {
		name string
		u    *elementUpdate
		e    *anchoredEntry
		want []string
	}{
		{"create only", upd, child(AttributeConfig{Name: "c", PlanModifiers: []string{"nonnull_state"}}, anchor{"s.l[].c", true}), []string{"nonnull_state", "replace"}},
		{"union", upd, child(AttributeConfig{Name: "k"}, anchor{"s.l[].k", true}), []string{"replace"}},
		{"updated", upd, child(AttributeConfig{Name: "u"}, anchor{"s.l[].u", true}), nil},
		{"object", upd, child(AttributeConfig{Name: "o"}, anchor{"s.l[].o", true}), nil},
		{"codec", upd, child(AttributeConfig{Name: "c", Codec: codecStorageAddress}, anchor{"s.l[].c", true}), nil},
		{"response_only", upd, child(AttributeConfig{Name: "c", ResponseOnly: true}, anchor{"s.l[].c", true}), nil},
		{"response anchor", upd, child(AttributeConfig{Name: "r"}, anchor{"s.l[].r", false}), nil},
		// The annotation is on the response property, but the create body has the path.
		{"response anchor, body path", upd, child(AttributeConfig{Name: "c"}, anchor{"s.l[].c", false}), []string{"replace"}},
		{"response_path", upd, child(AttributeConfig{Name: "c", ResponsePath: "s.x"}, anchor{"s.l[].c", true}), []string{"replace"}},
		{"outside the element", upd, child(AttributeConfig{Name: "c"}, anchor{"s.c", true}), nil},
		{"explicit outside the rule", upd, child(AttributeConfig{Name: "o", PlanModifiers: []string{"replace"}}, anchor{"s.l[].o", true}), []string{"replace"}},
		{"explicit on an updated child", upd, child(AttributeConfig{Name: "u", PlanModifiers: []string{"replace"}}, anchor{"s.l[].u", true}), []string{"replace"}},
		{"first_of", upd, child(AttributeConfig{Name: "v"}, anchor{"s.l[].n[].v", true}), nil},
		{"explicit on first_of", upd, child(AttributeConfig{Name: "v", PlanModifiers: []string{"replace"}}, anchor{"s.l[].n[].v", true}), []string{"replace"}},
		{"body_path", upd, child(AttributeConfig{Name: "c", BodyPath: "s.c"}, anchor{"s.l[].c", true}), nil},
		{"no element_update", nil, child(AttributeConfig{Name: "c", PlanModifiers: []string{"replace"}}, anchor{"s.l[].c", true}), []string{"replace"}},
	} {
		if err := run(c.u, c.e); err != nil || !reflect.DeepEqual(c.e.PlanModifiers, c.want) {
			t.Errorf("%s: got %v, %v, want %v", c.name, c.e.PlanModifiers, err, c.want)
		}
	}
	if err := run(upd, child(AttributeConfig{Name: "c", PlanModifiers: []string{"replace"}}, anchor{"s.l[].c", true})); err == nil {
		t.Error("an explicit replace under element_update must fail")
	}
	if err := run(&elementUpdate{Operation: "mod", Path: "typo"}, child(AttributeConfig{Name: "u"}, anchor{"s.l[].u", true})); err == nil {
		t.Error("an element_update path that is not an object in the body must fail")
	}
	scalar := &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: AttributeConfig{Name: "c"}, ElementUpdate: upd}, anchors: []anchor{{"s.l[].c", true}}}
	if err := inferChildReplace([]*anchoredEntry{scalar}, body, updates); err == nil {
		t.Error("element_update without a block must fail")
	}
}

func TestInferLabels(t *testing.T) {
	t.Parallel()
	str := func(path string, ptr bool) openapi.Field {
		return openapi.Field{JSONPath: path, Kind: openapi.Scalar, Type: "string", GoType: "string", IsPointer: ptr}
	}
	body := []openapi.Field{
		{JSONPath: "s.l", Kind: openapi.Array},
		str("s.l[].key", false), str("s.l[].value", false),
		{JSONPath: "s.x", Kind: openapi.Array},
		str("s.x[].key", false), str("s.x[].value", false), str("s.x[].extra", false),
		{JSONPath: "s.p", Kind: openapi.Array},
		str("s.p[].key", true), str("s.p[].value", false),
		{JSONPath: "s.o", Kind: openapi.Object},
		str("s.o.key", false), str("s.o.value", false),
		{JSONPath: "s.n", Kind: openapi.Array},
		str("s.n[].key", false),
		{JSONPath: "s.n[].value", Kind: openapi.Scalar, Type: "string", GoType: "NamedValue"},
		{JSONPath: "s.b", Kind: openapi.Array},
		str("s.b[].key", false), str("s.b[].value", false),
		{JSONPath: "s.u", Kind: openapi.Array},
		str("s.u[].key", false), str("s.u[].value", false),
		{JSONPath: "s.q", Kind: openapi.Array},
		str("s.q[].key", false), str("s.q[].value", false),
		{JSONPath: "s.m", Kind: openapi.Array},
		str("s.m[].key", false), str("s.m[].value", false),
	}
	// s.q has optional key and value in the response, s.m only an optional key.
	response := []openapi.Field{
		{JSONPath: "s.q", Kind: openapi.Array},
		str("s.q[].key", true), str("s.q[].value", true),
		{JSONPath: "s.m", Kind: openapi.Array},
		str("s.m[].key", true), str("s.m[].value", false),
		{JSONPath: "s.l", Kind: openapi.Array},
		str("s.l[].key", false), str("s.l[].value", false),
		{JSONPath: "s.n", Kind: openapi.Array},
		str("s.n[].key", false),
		{JSONPath: "s.n[].value", Kind: openapi.Scalar, Type: "string", GoType: "NamedValue"},
		{JSONPath: "s.r", Kind: openapi.Array},
		str("s.r[].key", false), str("s.r[].value", false),
		{JSONPath: "s.u", Kind: openapi.Array},
		str("s.u[].key", false), str("s.u[].value", false),
	}
	// The update body has s.l as labels and s.u as a list of strings.
	update := []openapi.Field{
		{JSONPath: "s.l", Kind: openapi.Array},
		str("s.l[].key", false), str("s.l[].value", false),
		{JSONPath: "s.u", Kind: openapi.Array, Items: "string"},
	}
	entry := func(parent string, a AttributeConfig, at anchor) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: a, Parent: parent}, anchors: []anchor{at}}
	}
	for _, c := range []struct {
		name string
		e    *anchoredEntry
		want string
	}{
		{"labels", entry("", AttributeConfig{}, anchor{"s.l", true}), codecLabels},
		{"response anchor", entry("", AttributeConfig{}, anchor{"s.l", false}), codecLabels},
		{"named Go type", entry("", AttributeConfig{}, anchor{"s.n", true}), ""},
		{"body only", entry("", AttributeConfig{}, anchor{"s.b", true}), ""},
		{"update as strings", entry("", AttributeConfig{}, anchor{"s.u", true}), ""},
		{"update as strings, no_update", entry("", AttributeConfig{NoUpdate: true}, anchor{"s.u", true}), codecLabels},
		{"response only", entry("", AttributeConfig{}, anchor{"s.r", false}), ""},
		{"extra child", entry("", AttributeConfig{}, anchor{"s.x", true}), ""},
		{"optional key", entry("", AttributeConfig{}, anchor{"s.p", true}), ""},
		{"optional response key and value", entry("", AttributeConfig{}, anchor{"s.q", true}), codecLabels},
		{"optional response key only", entry("", AttributeConfig{}, anchor{"s.m", true}), ""},
		{"object", entry("", AttributeConfig{}, anchor{"s.o", true}), ""},
		{"block", entry("", AttributeConfig{Block: blockSet}, anchor{"s.l", true}), ""},
		{"other codec", entry("", AttributeConfig{Codec: codecTags}, anchor{"s.l", true}), codecTags},
		{"child", entry("p", AttributeConfig{}, anchor{"s.l", true}), ""},
	} {
		if err := inferLabels([]*anchoredEntry{c.e}, body, response, update); err != nil || c.e.Codec != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.name, c.e.Codec, err, c.want)
		}
	}
	if err := inferLabels([]*anchoredEntry{entry("", AttributeConfig{Codec: codecLabels}, anchor{"s.l", true})}, body, response, update); err == nil {
		t.Error("an explicit labels codec must fail")
	}
}

func TestInferResponseOnly(t *testing.T) {
	t.Parallel()
	body := []openapi.Field{{JSONPath: "s.b"}}
	update := []openapi.Field{{JSONPath: "s.u"}}
	entry := func(parent string, a AttributeConfig, anchors ...anchor) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: a, Parent: parent}, anchors: anchors}
	}
	for _, c := range []struct {
		name string
		e    *anchoredEntry
		want bool
	}{
		{"response anchor", entry("", AttributeConfig{}, anchor{"s.r", false}), true},
		{"body anchor", entry("", AttributeConfig{}, anchor{"s.b", true}), false},
		// The annotation is on the response property, but the create body has the path.
		{"response anchor, body path", entry("", AttributeConfig{}, anchor{"s.b", false}), false},
		{"update only", entry("", AttributeConfig{}, anchor{"s.u", false}), false},
		{"explicit on a body path", entry("", AttributeConfig{ResponseOnly: true}, anchor{"s.b", true}), true},
		{"child", entry("p", AttributeConfig{}, anchor{"s.r", false}), false},
		{"explicit child", entry("p", AttributeConfig{ResponseOnly: true}, anchor{"s.b", true}), true},
	} {
		if err := inferResponseOnly([]*anchoredEntry{c.e}, body, update); err != nil || c.e.ResponseOnly != c.want {
			t.Errorf("%s: got %v, %v, want %v", c.name, c.e.ResponseOnly, err, c.want)
		}
	}
	redundant := entry("", AttributeConfig{ResponseOnly: true}, anchor{"s.r", false})
	if err := inferResponseOnly([]*anchoredEntry{redundant}, body, update); err == nil {
		t.Error("redundant response_only: inferResponseOnly must fail")
	}
}

func TestInferState(t *testing.T) {
	t.Parallel()
	body := []openapi.Field{
		{JSONPath: "s", Kind: openapi.Object, Required: true},
		{JSONPath: "s.o", Kind: openapi.Scalar},                 // Optional and Computed
		{JSONPath: "s.q", Kind: openapi.Scalar, Required: true}, // Required
		{JSONPath: "s.b", Kind: openapi.Scalar},                 // Optional, body only
		{JSONPath: "s.l", Kind: openapi.Array},
	}
	response := []openapi.Field{
		{JSONPath: "s.o", Kind: openapi.Scalar},
		{JSONPath: "s.q", Kind: openapi.Scalar},
		{JSONPath: "s.r", Kind: openapi.Union},
		{JSONPath: "s.u", Kind: openapi.Scalar},
		{JSONPath: "s.l", Kind: openapi.Array},
	}
	update := []openapi.Field{{JSONPath: "s.u", Kind: openapi.Scalar}}
	entry := func(parent string, a AttributeConfig, noState bool, path string) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: a, Parent: parent, NoState: noState}, anchors: []anchor{{path, true}}}
	}
	state := []string{"state"}
	for _, c := range []struct {
		name string
		e    *anchoredEntry
		want []string
	}{
		{"optional computed", entry("", AttributeConfig{}, false, "s.o"), state},
		{"response only union", entry("", AttributeConfig{}, false, "s.r"), state},
		{"update only", entry("", AttributeConfig{}, false, "s.u"), state},
		// Without the update body, s.u is only Computed, and no_computed fails.
		{"update only, no_computed", entry("", AttributeConfig{NoComputed: true}, false, "s.u"), nil},
		{"response_path", entry("", AttributeConfig{ResponsePath: "s.r"}, false, "s.b"), state},
		{"nonnull_state", entry("", AttributeConfig{PlanModifiers: []string{"nonnull_state"}}, false, "s.o"), []string{"nonnull_state"}},
		{"create_default", entry("", AttributeConfig{CreateDefault: "d"}, false, "s.b"), state},
		{"before replace", entry("", AttributeConfig{PlanModifiers: []string{"replace"}}, false, "s.o"), []string{"state", "replace"}},
		{"optional", entry("", AttributeConfig{}, false, "s.b"), nil},
		{"no_computed", entry("", AttributeConfig{NoComputed: true}, false, "s.o"), nil},
		{"create_only", entry("", AttributeConfig{CreateOnly: true}, false, "s.o"), nil},
		{"array", entry("", AttributeConfig{}, false, "s.l"), nil},
		{"codec", entry("", AttributeConfig{Codec: "tags"}, false, "s.o"), nil},
		{"no_state", entry("", AttributeConfig{}, true, "s.o"), nil},
		{"explicit on required", entry("", AttributeConfig{PlanModifiers: state}, false, "s.q"), state},
		{"child", entry("p", AttributeConfig{}, false, "s.o"), nil},
	} {
		if err := inferState([]*anchoredEntry{c.e}, body, response, update); err != nil || !reflect.DeepEqual(c.e.PlanModifiers, c.want) {
			t.Errorf("%s: got %v, %v, want %v", c.name, c.e.PlanModifiers, err, c.want)
		}
	}
	for _, c := range []struct {
		name string
		e    *anchoredEntry
	}{
		{"redundant state", entry("", AttributeConfig{PlanModifiers: state}, false, "s.o")},
		{"no_state and state", entry("", AttributeConfig{PlanModifiers: state}, true, "s.o")},
		{"no_state and nonnull_state", entry("", AttributeConfig{PlanModifiers: []string{"nonnull_state"}}, true, "s.o")},
		{"no_state on Optional", entry("", AttributeConfig{}, true, "s.b")},
		{"no_state on a child", entry("p", AttributeConfig{}, true, "s.o")},
	} {
		if err := inferState([]*anchoredEntry{c.e}, body, response, update); err == nil {
			t.Errorf("%s: inferState must fail", c.name)
		}
	}
}

func TestInferSensitive(t *testing.T) {
	t.Parallel()
	body := []openapi.Field{{JSONPath: "s.p", Format: "password"}, {JSONPath: "s.x"}}
	response := []openapi.Field{{JSONPath: "s.r", Format: "password"}, {JSONPath: "s.p"}}
	entry := func(a AttributeConfig, anchors ...anchor) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: a}, anchors: anchors}
	}
	for _, c := range []struct {
		name string
		e    *anchoredEntry
		want bool
	}{
		{"body password", entry(AttributeConfig{}, anchor{"s.p", true}), true},
		{"response password", entry(AttributeConfig{}, anchor{"s.r", false}), true},
		// The response field at s.p has no format, but the body field has.
		{"body and response", entry(AttributeConfig{}, anchor{"s.p", true}, anchor{"s.p", false}), true},
		// The response field at s.p has no format, but the create body binds the same path.
		{"response anchor, body password", entry(AttributeConfig{}, anchor{"s.p", false}), true},
		{"response_path", entry(AttributeConfig{ResponsePath: "s.r"}, anchor{"s.x", true}), true},
		// response_only binds only the response field at s.p, which has no format.
		{"response_only", entry(AttributeConfig{ResponseOnly: true}, anchor{"s.p", false}), false},
		{"plain", entry(AttributeConfig{}, anchor{"s.x", true}), false},
		{"child", &anchoredEntry{attributeEntry: attributeEntry{Parent: "p"}, anchors: []anchor{{"s.r", false}}}, true},
		{"explicit", entry(AttributeConfig{Sensitive: true}, anchor{"s.x", true}), true},
	} {
		if err := inferSensitive([]*anchoredEntry{c.e}, body, response); err != nil || c.e.Sensitive != c.want {
			t.Errorf("%s: got %v, %v, want %v", c.name, c.e.Sensitive, err, c.want)
		}
	}
	if err := inferSensitive([]*anchoredEntry{entry(AttributeConfig{Sensitive: true}, anchor{"s.p", true})}, body, response); err == nil {
		t.Error("redundant sensitive: inferSensitive must fail")
	}
}

// TestReplaceHooks checks that the core calls the replace hook of an extension key on every attribute
// that has the key, child or top-level, and uses its decision. It does not run in parallel: it writes
// the registry.
//
//nolint:paralleltest // The registry write must finish before the parallel tests read it.
func TestReplaceHooks(t *testing.T) {
	var calls []string
	RegisterExtKeys(map[string]ExtKey{"test_replace": {Replace: func(_ map[string]yaml.Node, top, createOnly bool) (bool, error) {
		calls = append(calls, fmt.Sprintf("top=%v createOnly=%v", top, createOnly))
		if !top {
			return false, errors.New("no children")
		}
		return false, nil
	}}})
	body := []openapi.Field{{JSONPath: "s.c", Kind: openapi.Scalar}}
	var topEntry, childEntry attributeEntry
	topEntry.Ext = map[string]yaml.Node{"test_replace": {}}
	childEntry.Parent, childEntry.Ext = "p", map[string]yaml.Node{"test_replace": {}}
	top := &anchoredEntry{attributeEntry: topEntry, anchors: []anchor{{"s.c", true}}}
	if err := inferReplace([]*anchoredEntry{top}, body, nil); err != nil || len(top.PlanModifiers) != 0 {
		t.Errorf("top-level hook decision: modifiers %v, err %v; want none", top.PlanModifiers, err)
	}
	child := &anchoredEntry{attributeEntry: childEntry, anchors: []anchor{{"s.c", true}}}
	if err := inferReplace([]*anchoredEntry{child}, body, nil); err == nil {
		t.Error("a hook error on a child must fail inferReplace")
	}
	if want := []string{"top=true createOnly=true", "top=false createOnly=false"}; !reflect.DeepEqual(calls, want) {
		t.Errorf("hook calls %v, want %v", calls, want)
	}
}

// TestRejectHookKeys checks that a hook key on a resource attribute fails, since no hook checks it.
//
//nolint:paralleltest // Reads the registry, which TestReplaceHooks writes, so it runs after it.
func TestRejectHookKeys(t *testing.T) {
	RegisterExtKeys(map[string]ExtKey{"test_hook": {Replace: func(map[string]yaml.Node, bool, bool) (bool, error) { return false, nil }}})
	node := yaml.Node{Kind: yaml.ScalarNode, Value: "x"}
	if err := rejectHookKeys([]AttributeConfig{{Name: "a", Ext: map[string]yaml.Node{"test_hook": node}}}); err == nil {
		t.Error("a hook key on a resource attribute must fail")
	}
	if err := rejectHookKeys([]AttributeConfig{{Name: "a"}}); err != nil {
		t.Errorf("no key: %v", err)
	}
}
