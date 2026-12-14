package codegen

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"go.yaml.in/yaml/v3"
)

// resourceEntry is one resource file, such as internal/service/containerregistry/container_registry.yaml.
type resourceEntry struct {
	Name           string            `yaml:"name"`
	Create         string            `yaml:"create"`
	Read           string            `yaml:"read"`
	Update         string            `yaml:"update"`
	Delete         string            `yaml:"delete"`
	SchemaVersion  int               `yaml:"schema_version"`
	Description    string            `yaml:"description"`
	Lifecycle      string            `yaml:"lifecycle"`
	BeforeCreate   string            `yaml:"before_create"`
	BeforeDelete   string            `yaml:"before_delete"`
	AfterDelete    string            `yaml:"after_delete"`
	RetryBusy      bool              `yaml:"retry_busy"`
	IDFrom         string            `yaml:"id_from"`
	UpdateAsCreate bool              `yaml:"update_as_create"`
	DeleteEmpty    []string          `yaml:"delete_empty"`
	Attributes     []AttributeConfig `yaml:"attributes"` // attributes without an API field
	// Derive all adds an entry for each field without one, see deriveAll. Exclude and Map adjust it.
	Derive     string                    `yaml:"derive"`
	Exclude    []string                  `yaml:"exclude"`
	Map        map[string]attributeEntry `yaml:"map"` // by JSON path, such as region; no_state works too
	SetBy      map[string]string         `yaml:"set_by"`
	Wait       WaitConfig                `yaml:"wait"`
	Parent     *ParentConfig             `yaml:"parent"`
	DataSource bool                      `yaml:"data_source"`
	Ephemeral  bool                      `yaml:"ephemeral"`
}

// attributeEntry is one x-terraform entry of a property. The property gives the path.
type attributeEntry struct {
	AttributeConfig

	Parent string // Terraform path of the enclosing block, empty at the top
	// NoState keeps a Computed top-level scalar unknown in the plan: it gets no
	// state plan modifier.
	NoState bool
	// ElementUpdate names the operation that updates one element of a block.
	// A create-body scalar child missing from its body gets replace.
	ElementUpdate *elementUpdate
}

// UnmarshalYAML reads the attribute keys, then the keys of a property entry. Each of those is
// decoded strictly from its value and removed from Ext.
func (e *attributeEntry) UnmarshalYAML(n *yaml.Node) error {
	// decodeStrict keeps the nested structs strict, such as collection. The inline map takes the rest.
	if err := decodeStrict(n, &e.AttributeConfig); err != nil {
		return fmt.Errorf("attribute: %w", err)
	}
	if err := takeEntryKey(e.Ext, "parent", &e.Parent); err != nil {
		return err
	}
	if err := takeEntryKey(e.Ext, "no_state", &e.NoState); err != nil {
		return err
	}
	return takeEntryKey(e.Ext, "element_update", &e.ElementUpdate)
}

// takeEntryKey decodes the value of a property-only key into out, then removes the key from ext.
func takeEntryKey[T any](ext map[string]yaml.Node, key string, out *T) error {
	v, ok := ext[key]
	if !ok {
		return nil
	}
	delete(ext, key)
	if err := DecodeExt(v, out); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

// canonicalEntry returns e with its extension values in canonical form, so two entries compare by value.
func canonicalEntry(e attributeEntry) attributeEntry {
	e.Ext = canonicalExt(e.Ext)
	return e
}

// elementUpdate is an operation and the path of the block element in its body.
type elementUpdate struct {
	Operation string `yaml:"operation"`
	Path      string `yaml:"path"` // such as storage, for storage.title
}

// anchoredEntry is an entry with the JSON paths of its property.
type anchoredEntry struct {
	attributeEntry

	anchors []anchor // body paths first, then response paths
	at      anchor   // the chosen anchor
}

type anchor struct {
	jsonPath string
	inBody   bool // the property is in the create body, else in the read response
}

// Derive builds the mapping of a resource from its resource file and the spec.
// Attributes follow the spec order: the create body first, then the read response.
func Derive(doc *openapi3.T, res resourceEntry) (ResourceConfig, error) {
	name := res.Name
	if err := checkEntryOps(res); err != nil {
		return ResourceConfig{}, err
	}
	if res.Ephemeral {
		res.DataSource = true // an ephemeral resource is a read-only data source
	}
	if res.DataSource && res.Read == "" {
		res.Read = res.Create // a data source entry is on its read operation
	}
	if res.DataSource && res.Create == "" {
		res.Create = res.Read // the generator reads the request of a data source from create
	}
	config := ResourceConfig{
		Name: res.Name, SchemaVersion: res.SchemaVersion, Description: res.Description,
		Create: res.Create, Read: res.Read, Update: res.Update, Delete: res.Delete,
		Lifecycle: res.Lifecycle, BeforeCreate: res.BeforeCreate, BeforeDelete: res.BeforeDelete, AfterDelete: res.AfterDelete,
		RetryBusy: res.RetryBusy, IDFrom: res.IDFrom,
		UpdateAsCreate: res.UpdateAsCreate, DeleteEmpty: res.DeleteEmpty,
		Derive: res.Derive, SetBy: res.SetBy, Wait: res.Wait, Parent: res.Parent, DataSource: res.DataSource, Ephemeral: res.Ephemeral,
	}
	in, err := deriveInputs(doc, res, config)
	if err != nil {
		return config, fmt.Errorf("%s: %w", name, err)
	}
	config.Parent = in.parent
	entries, body, response, update, writable := in.entries, in.body, in.response, in.update, in.writable
	for _, infer := range []func() error{
		func() error { return inferWriteOnly(entries) },
		func() error { return inferResponseOnly(entries, body, update) },
		func() error {
			if res.DataSource {
				return nil // a data source has no plan modifiers
			}
			return inferState(entries, body, response, update)
		},
		func() error { return inferLabels(entries, body, response, update) },
		func() error { return inferSensitive(entries, body, response) },
		func() error { return inferReplace(entries, body, update) },
		func() error {
			if res.Derive != deriveAllValue {
				return nil
			}
			return inferSpecValidators(entries, body, writable)
		},
	} {
		if err := infer(); err != nil {
			return config, fmt.Errorf("%s: %w", name, err)
		}
	}
	if err := placeEntries(entries); err != nil {
		return config, fmt.Errorf("%s: %w", name, err)
	}
	elementBodies, err := elementUpdateBodies(doc, entries)
	if err != nil {
		return config, fmt.Errorf("%s: %w", name, err)
	}
	if err := inferChildReplace(entries, body, elementBodies); err != nil {
		return config, fmt.Errorf("%s: %w", name, err)
	}
	config.Attributes = slices.Concat(childAttributes(entries, ""), res.Attributes, parentAttributes(config))
	return config, checkDerived(name, config, res.Attributes)
}

// elementUpdateBodies returns the body of each element_update operation, by operation ID.
func elementUpdateBodies(doc *openapi3.T, entries []*anchoredEntry) (map[string][]openapi.Field, error) {
	bodies := map[string][]openapi.Field{}
	for _, e := range entries {
		if u := e.ElementUpdate; u != nil && bodies[u.Operation] == nil {
			op, err := openapi.LookupOperation(doc, u.Operation)
			if err != nil {
				return nil, fmt.Errorf("attribute %q: element_update: %w", Join(e.Parent, e.Name), err)
			}
			bodies[u.Operation] = op.Body
		}
	}
	return bodies, nil
}

// checkEntryOps fails on a resource file without a name or without the operation that Derive starts from:
// create for a resource, read for a data source.
func checkEntryOps(res resourceEntry) error {
	switch {
	case res.Name == "":
		return errors.New("resource: name is required")
	case (res.DataSource || res.Ephemeral) && res.Read == "" && res.Create == "":
		return fmt.Errorf("resource %q: read is required", res.Name)
	case !res.DataSource && !res.Ephemeral && res.Create == "":
		return fmt.Errorf("resource %q: create is required", res.Name)
	}
	return nil
}

// collectEntries lists each entry once, with its property in the create body,
// the read response or both. One property can carry several entries. An entry
// on two properties of one operation is an error.
func collectEntries(name string, body, response []openapi.Field) ([]*anchoredEntry, error) {
	type key struct{ parent, name string }
	seen := map[key]*anchoredEntry{}
	var out []*anchoredEntry
	for i, fields := range [][]openapi.Field{body, response} {
		for _, f := range fields {
			byResource, _ := f.Terraform.(map[string]any)
			if byResource[name] == nil {
				continue
			}
			var list []attributeEntry
			if err := decodeStrict(byResource[name], &list); err != nil {
				return nil, fmt.Errorf("%s at %s: %w", openapi.TerraformKey, f.JSONPath, err)
			}
			for _, e := range list {
				if err := checkExtNames(e.Ext); err != nil {
					return nil, fmt.Errorf("%s at %s: %s: %w", openapi.TerraformKey, f.JSONPath, e.Name, err)
				}
				k := key{e.Parent, e.Name}
				if prev, ok := seen[k]; ok {
					// The same property is in the body and the response, or a shared schema repeats.
					if !reflect.DeepEqual(canonicalEntry(prev.attributeEntry), canonicalEntry(e)) {
						return nil, fmt.Errorf("attribute %q: two different entries", Join(e.Parent, e.Name))
					}
					for _, a := range prev.anchors {
						if a.inBody == (i == 0) {
							return nil, fmt.Errorf("attribute %q: on %s and %s", Join(e.Parent, e.Name), a.jsonPath, f.JSONPath)
						}
					}
					prev.anchors = append(prev.anchors, anchor{f.JSONPath, i == 0})
					continue
				}
				a := &anchoredEntry{attributeEntry: e, anchors: []anchor{{f.JSONPath, i == 0}}}
				seen[k] = a
				out = append(out, a)
			}
		}
	}
	return out, nil
}

// inferResponseOnly sets response_only on each top-level entry that only the
// read response carries: the create body and the update body lack its path.
// An explicit response_only is for a path that a request has, to read it only.
// shortcut: top-level only. A child such as template.id shares its property
// with a body attribute, so it keeps response_only in the resource file.
func inferResponseOnly(entries []*anchoredEntry, body, update []openapi.Field) error {
	created, updated := FieldIndex(body), FieldIndex(update)
	for _, e := range entries {
		if e.Parent != "" {
			continue
		}
		path := e.anchors[0].jsonPath // a top-level path is the JSON path of the property
		_, inBody := created[path]
		_, inUpdate := updated[path]
		// A oneOf branch field is in the body too. Its bare path is not in the index.
		if inBody || inUpdate || hasBranchField(created, path) || hasBranchField(updated, path) {
			continue
		}
		if e.ResponseOnly {
			return fmt.Errorf("attribute %q: response_only is inferred, remove it", e.Name)
		}
		e.ResponseOnly = true
	}
	return nil
}

// inferState adds the state plan modifier to each Computed top-level scalar.
// The resolver's lookup and attrFlags decide Computed. no_state leaves a
// scalar out. An explicit nonnull_state replaces state. An explicit state is
// only for a scalar that the rule leaves out, such as a Required one.
// shortcut: top-level only. Children keep state or nonnull_state in the resource file.
func inferState(entries []*anchoredEntry, body, response, update []openapi.Field) error {
	g := &resolver{body: FieldIndex(body), resp: FieldIndex(response), upd: FieldIndex(update)}
	for _, e := range entries {
		if e.Parent != "" {
			if e.NoState {
				return fmt.Errorf("attribute %q: no_state is for top-level attributes", Join(e.Parent, e.Name))
			}
			continue
		}
		a := e.AttributeConfig
		a.Path = e.anchors[0].jsonPath // a top-level path is the JSON path of the property
		f, rf, p := g.lookup(a, "")
		if !p.body {
			f = rf
		}
		flags, err := g.attrFlags(a, "", f, p)
		if err != nil {
			return fmt.Errorf("attribute %q: %w", e.Name, err)
		}
		// A scalar below a list is a list of it: pluckList.
		computed := strings.Contains(flags, "Computed: true") && a.Codec == "" && !strings.Contains(a.Path, "[]") &&
			(f.Kind == openapi.Scalar || f.Kind == openapi.Union)
		explicit := slices.Contains(a.PlanModifiers, "state")
		switch {
		case e.NoState && (!computed || explicit || slices.Contains(a.PlanModifiers, "nonnull_state")):
			return fmt.Errorf("attribute %q: no_state is for a Computed scalar without state", e.Name)
		case computed && !e.NoState && explicit:
			return fmt.Errorf("attribute %q: state is inferred, remove it", e.Name)
		case computed && !e.NoState && !slices.Contains(a.PlanModifiers, "nonnull_state"):
			e.PlanModifiers = slices.Concat([]string{"state"}, a.PlanModifiers)
		}
	}
	return nil
}

// inferWriteOnly renames each write_only entry to <name>_wo. The attribute is create-only and
// sensitive, and it is never updated: its value is loaded from the config, never stored.
func inferWriteOnly(entries []*anchoredEntry) error {
	for _, e := range entries {
		if !e.WriteOnly {
			continue
		}
		switch {
		case e.Parent != "" || e.Block != "" || len(e.Attributes) > 0 || e.Codec != "":
			return fmt.Errorf("attribute %q: write_only is for a top-level scalar without codec or block", e.Name)
		case e.Computed || e.Default != nil || e.NoState:
			return fmt.Errorf("attribute %q: write_only cannot be computed, default or no_state", e.Name)
		}
		e.Name += "_wo"
		e.CreateOnly = true
		e.Sensitive = true
	}
	return nil
}

// inferLabels sets the labels codec on each top-level list of {key, value}
// objects with two required Go strings. The list is at one path in the create
// body and the read response. The update body has it too, unless the body
// lacks the path or no_update is set. tfconv.SetLabels and LabelsFrom take
// that shape. An entry with block, attributes or another codec keeps its mapping.
func inferLabels(entries []*anchoredEntry, body, response, update []openapi.Field) error {
	updated := FieldIndex(update)
	for _, e := range entries {
		if e.Parent != "" || e.Block != "" || len(e.Attributes) > 0 {
			continue
		}
		path := e.anchors[0].jsonPath
		_, inUpdate := updated[path]
		if !isLabels(body, path) || !isResponseLabels(response, path) || (inUpdate && !e.NoUpdate && !isLabels(update, path)) {
			continue
		}
		switch e.Codec {
		case codecLabels:
			return fmt.Errorf("attribute %q: codec %s is inferred, remove it", e.Name, codecLabels)
		case "":
			e.Codec = codecLabels
		}
	}
	return nil
}

// isLabels reports whether the field at path is a list of objects with exactly
// the required string children key and value.
func isLabels(fields []openapi.Field, path string) bool {
	ok, optional := labelChildren(fields, path)
	return ok && !optional
}

// isResponseLabels is isLabels that also accepts both children optional.
// tfconv.LabelsFromPointers reads that shape.
func isResponseLabels(fields []openapi.Field, path string) bool {
	ok, _ := labelChildren(fields, path)
	return ok
}

// labelChildren reports whether the field at path is a list of objects with
// exactly the string children key and value, both required or both optional.
// optional is true when both are optional.
func labelChildren(fields []openapi.Field, path string) (ok, optional bool) {
	if FieldIndex(fields)[path].Kind != openapi.Array {
		return false, false
	}
	var children []string
	ptrs := 0
	for _, f := range fields {
		rel, ok := strings.CutPrefix(f.JSONPath, path+"[].")
		if !ok || strings.Contains(rel, ".") {
			continue
		}
		if f.Kind != openapi.Scalar || f.GoType != oapiString {
			return false, false
		}
		if f.IsPointer {
			ptrs++
		}
		children = append(children, rel)
	}
	slices.Sort(children)
	if !slices.Equal(children, []string{"key", "value"}) || (ptrs != 0 && ptrs != len(children)) {
		return false, false
	}
	return true, ptrs > 0
}

// inferSensitive sets sensitive on each entry with format: password on a field
// it binds: an anchor path in the create body or the read response, or a
// top-level body_path or response_path. An explicit sensitive is for a
// property without that format.
// shortcut: a child's response_path is relative to the response element and
// is not checked. Check it when a child maps a password.
func inferSensitive(entries []*anchoredEntry, body, response []openapi.Field) error {
	created, read := FieldIndex(body), FieldIndex(response)
	for _, e := range entries {
		paths := []string{}
		for _, a := range e.anchors {
			paths = append(paths, a.jsonPath)
		}
		if e.Parent == "" {
			paths = append(paths, e.BodyPath, e.ResponsePath)
		}
		password := false
		for _, p := range paths {
			// response_only sends nothing, so it binds only the read response.
			password = password || (!e.ResponseOnly && created[p].Format == "password") || read[p].Format == "password"
		}
		if !password {
			continue
		}
		if e.Sensitive {
			return fmt.Errorf("attribute %q: sensitive is inferred, remove it", Join(e.Parent, e.Name))
		}
		e.Sensitive = true
	}
	return nil
}

// inferReplace adds the replace plan modifier to each create-only top-level scalar: the create body
// has its path, and the update body does not, or no_update leaves it out. Extension hooks may decide
// otherwise, such as updated_by for a scalar that an update workflow changes. Codec attributes, such as
// simple_backup, take no plan modifiers.
func inferReplace(entries []*anchoredEntry, body, update []openapi.Field) error {
	created := FieldIndex(body)
	updated := FieldIndex(update)
	for _, e := range entries {
		top := e.Parent == ""
		createOnly := false
		if top {
			if slices.Contains(e.PlanModifiers, "replace") {
				return fmt.Errorf("attribute %q: replace is inferred, remove it", e.Name)
			}
			path := e.anchors[0].jsonPath // a top-level path is the JSON path of the property
			f, inBody := created[path]
			_, inUpdate := updated[path]
			createOnly = inBody && !e.ResponseOnly && (!inUpdate || e.NoUpdate) &&
				e.Codec == "" && (f.Kind == openapi.Scalar || f.Kind == openapi.Union)
		}
		replace, ran, err := applyReplaceHooks(e.Ext, top, createOnly)
		if err != nil {
			return fmt.Errorf("attribute %q: %w", Join(e.Parent, e.Name), err)
		}
		if !ran {
			replace = top && createOnly
		}
		// A write-only plan value is always null, so replace could never fire on it.
		if replace && !e.WriteOnly {
			e.PlanModifiers = append(slices.Clone(e.PlanModifiers), "replace")
		}
	}
	return nil
}

// inferChildReplace adds the replace plan modifier to each scalar child of a
// block with element_update. The create body has the child's path, inside the
// element, and the update body lacks it at element_update.path. Codec and
// response_only children take no replace. An explicit replace is for a child
// that the rule leaves out, such as a first_of child. Run it after placeEntries.
func inferChildReplace(entries []*anchoredEntry, body []openapi.Field, updates map[string][]openapi.Field) error {
	created := FieldIndex(body)
	byPath := map[string]*anchoredEntry{}
	for _, e := range entries {
		byPath[Join(e.Parent, e.Name)] = e
	}
	for _, e := range entries {
		if u := e.ElementUpdate; u != nil {
			if e.Block == "" {
				return fmt.Errorf("attribute %q: element_update is for blocks", Join(e.Parent, e.Name))
			}
			if FieldIndex(updates[u.Operation])[u.Path].Kind != openapi.Object {
				return fmt.Errorf("attribute %q: element_update: %s has no object %q in its body", Join(e.Parent, e.Name), u.Operation, u.Path)
			}
		}
		p := byPath[e.Parent]
		if e.Parent == "" || p.ElementUpdate == nil {
			continue
		}
		// The annotation can be on the response property while the create body has the path.
		variant, _, err := branchOf(created, p.AttributeConfig)
		if err != nil {
			return err
		}
		f, inBody := lookup(created, e.at.jsonPath, variant)
		_, inside := relative(p.at.jsonPath, e.at.jsonPath)
		_, updated := FieldIndex(updates[p.ElementUpdate.Operation])[Join(p.ElementUpdate.Path, e.Path)]
		add := inBody && inside && e.BodyPath == "" && e.FirstOf == "" && !e.ResponseOnly && !updated &&
			e.Codec == "" && (f.Kind == openapi.Scalar || f.Kind == openapi.Union)
		switch {
		case add && slices.Contains(e.PlanModifiers, "replace"):
			return fmt.Errorf("attribute %q: replace is inferred, remove it", Join(e.Parent, e.Name))
		case add:
			e.PlanModifiers = append(slices.Clone(e.PlanModifiers), "replace")
		}
	}
	return nil
}

// buildTree places entries under their parents and derives their paths.
func buildTree(entries []*anchoredEntry) ([]AttributeConfig, error) {
	if err := placeEntries(entries); err != nil {
		return nil, err
	}
	return childAttributes(entries, ""), nil
}

// placeEntries places each entry under its parent and sets its path.
func placeEntries(entries []*anchoredEntry) error {
	byPath := map[string]*anchoredEntry{}
	for _, e := range entries {
		byPath[Join(e.Parent, e.Name)] = e
	}
	// Parents first, so a child sees the anchor its parent chose.
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, func(a, b *anchoredEntry) int {
		return depth(a.Parent) - depth(b.Parent)
	})
	for _, e := range sorted {
		parentAnchor := ""
		if e.Parent != "" {
			p, ok := byPath[e.Parent]
			if !ok {
				return fmt.Errorf("attribute %q: no parent %q", Join(e.Parent, e.Name), e.Parent)
			}
			parentAnchor = p.at.jsonPath
		}
		if err := e.place(parentAnchor); err != nil {
			return fmt.Errorf("attribute %q: %w", Join(e.Parent, e.Name), err)
		}
	}
	return nil
}

func childAttributes(entries []*anchoredEntry, parent string) []AttributeConfig {
	var out []AttributeConfig
	for _, e := range entries {
		if e.Parent != parent {
			continue
		}
		a := e.AttributeConfig
		a.Attributes = append(childAttributes(entries, Join(parent, a.Name)), a.Attributes...)
		out = append(out, a)
	}
	return out
}

// place picks the anchor under the parent subtree and sets the relative path.
// A path below one more list of the parent gives first_of. An anchor outside
// the subtree gives the last segment as path, plus body_path or response_path.
func (e *anchoredEntry) place(parentAnchor string) error {
	if e.Path != "" {
		return errors.New("path comes from the property")
	}
	inside := 0
	for _, a := range e.anchors {
		if _, ok := relative(parentAnchor, a.jsonPath); ok {
			inside++
		}
	}
	if inside > 0 && inside < len(e.anchors) {
		return fmt.Errorf("%v: one anchor is outside the parent, one is inside", e.anchors)
	}
	for _, a := range e.anchors {
		rel, ok := relative(parentAnchor, a.jsonPath)
		if !ok {
			continue
		}
		e.at = a
		list, rest, found := strings.Cut(rel, "[].")
		switch {
		case !found:
			e.Path = rel
		case parentAnchor == "" && (a.inBody || strings.Contains(rest, "[]")):
			return fmt.Errorf("%s: a top-level attribute inside a list must be one response scalar below one list", a.jsonPath)
		case parentAnchor == "":
			e.Path = rel // a list of the scalar of each element: pluckList
		case strings.Contains(rest, "[]"):
			return fmt.Errorf("%s is more than one list below the parent", a.jsonPath)
		case e.FirstOf != "":
			return errors.New("first_of comes from the property")
		default:
			e.FirstOf, e.Path = list, rest
		}
		return nil
	}
	e.at = e.anchors[0]
	if e.BodyPath != "" || e.ResponsePath != "" {
		return fmt.Errorf("%s is outside the parent: body_path and response_path come from it", e.at.jsonPath)
	}
	e.Path = e.at.jsonPath[strings.LastIndex(e.at.jsonPath, ".")+1:]
	if e.at.inBody {
		e.BodyPath = e.at.jsonPath
	} else {
		e.ResponsePath = e.at.jsonPath
	}
	return nil
}

// relative returns child relative to the parent element path.
func relative(parent, child string) (string, bool) {
	if parent == "" {
		return child, true
	}
	rel, ok := strings.CutPrefix(child, parent+"[].")
	if !ok {
		rel, ok = strings.CutPrefix(child, parent+".")
	}
	return rel, ok
}

func depth(path string) int {
	if path == "" {
		return 0
	}
	return strings.Count(path, ".") + 1
}

// decodeStrict decodes an x-terraform value and rejects unknown keys.
func decodeStrict(v, out any) error {
	raw, err := yaml.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

// checkDerived fails on an attribute key that neither the core nor a registered extension knows, and on
// a hook key of a resource attribute.
func checkDerived(name string, config ResourceConfig, resourceAttrs []AttributeConfig) error {
	if err := checkExtKeys(config.Attributes); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if err := rejectHookKeys(resourceAttrs); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// rejectHookKeys fails on a resource attribute that has a key with a replace hook. Only a property entry
// is checked by the hooks, so such a key on a resource attribute would be ignored.
func rejectHookKeys(attrs []AttributeConfig) error {
	for _, a := range attrs {
		for k := range a.Ext {
			if extKeys[k].Replace != nil {
				return fmt.Errorf("attribute %s: %s is for a property entry", a.Name, k)
			}
		}
		if err := rejectHookKeys(a.Attributes); err != nil {
			return err
		}
	}
	return nil
}
