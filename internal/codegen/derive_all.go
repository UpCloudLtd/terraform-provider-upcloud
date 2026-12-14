package codegen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// deriveAllValue is the derive value that maps every top-level field of the spec.
const deriveAllValue = "all"

// pathParams returns the names of the path parameters of op, in path order, such as uuid and username.
func pathParams(op *openapi.Operation) []string {
	var out []string
	for _, p := range op.Params {
		if in, name, _ := strings.Cut(p.JSONPath, ":"); in == "path" {
			out = append(out, name)
		}
	}
	return out
}

// isTop reports whether f is a top-level field outside a oneOf branch.
func isTop(f openapi.Field) bool {
	return !strings.ContainsAny(f.JSONPath, ".[") && f.Variant == ""
}

// directChildren returns the fields one level below the object at path.
func directChildren(fields []openapi.Field, path string) []openapi.Field {
	var out []openapi.Field
	for _, f := range fields {
		if rel, ok := strings.CutPrefix(f.JSONPath, path+"."); ok && !strings.ContainsAny(rel, ".[") {
			out = append(out, f)
		}
	}
	return out
}

// deriveSpec is the input of deriveAll: the resource entry and the fields of its operations.
type deriveSpec struct {
	res            resourceEntry
	body, response []openapi.Field
	idParam        string // the path parameter of the read whose response field becomes id, or ""
}

// deriveAll adds an entry for each top-level field of the create body and the read response that
// has no entry yet. A field in both gets one entry with two anchors. An object of scalars gives one
// entry for each scalar, named by it. exclude leaves fields out, and map sets attribute keys of a
// field by its JSON path. A response field that an entry reads through response_path gets no entry.
// The field named as the read path parameter becomes id. Any other field shape is an error that
// names the keys to add.
func deriveAll(d deriveSpec, entries []*anchoredEntry) ([]*anchoredEntry, error) {
	excluded := map[string]bool{}
	for _, x := range d.res.Exclude {
		excluded[x] = true
	}
	taken := map[string]bool{} // JSON paths that an entry binds
	for _, e := range entries {
		for _, a := range e.anchors {
			taken[a.jsonPath] = true
		}
		taken[e.ResponsePath] = true
	}
	for k, m := range d.res.Map {
		if m.Parent != "" || m.ElementUpdate != nil {
			return nil, fmt.Errorf("map %s: parent and element_update are for property entries", k)
		}
		taken[m.ResponsePath] = true
	}
	used := map[string]bool{}
	byPath := map[string]*anchoredEntry{}
	add := func(f openapi.Field, inBody bool) {
		used[f.JSONPath] = true
		if e, ok := byPath[f.JSONPath]; ok {
			e.anchors = append(e.anchors, anchor{f.JSONPath, inBody})
			return
		}
		a := d.res.Map[f.JSONPath]
		if a.Name == "" {
			a.Name = f.JSONPath[strings.LastIndex(f.JSONPath, ".")+1:]
			if f.JSONPath == d.idParam {
				a.Name = "id"
			}
		}
		e := &anchoredEntry{attributeEntry: a, anchors: []anchor{{f.JSONPath, inBody}}}
		byPath[f.JSONPath] = e
		entries = append(entries, e)
	}
	for i, fields := range [][]openapi.Field{d.body, d.response} {
		inBody := i == 0
		for _, f := range fields {
			if !isTop(f) || excluded[f.JSONPath] || (taken[f.JSONPath] && byPath[f.JSONPath] == nil) {
				continue
			}
			// A response field that an entry takes is skipped. A body field is not: it anchors the entry.
			skip := maps.Clone(excluded)
			if !inBody {
				maps.Copy(skip, taken)
			}
			if err := deriveField(fields, f, skip, func(f openapi.Field) { add(f, inBody) }); err != nil {
				return nil, err
			}
		}
	}
	if err := checkDeriveKeys(d, used); err != nil {
		return nil, err
	}
	return entries, checkNames(entries)
}

// checkDeriveKeys fails when exclude or map names a field that deriveAll did not see or use.
func checkDeriveKeys(d deriveSpec, used map[string]bool) error {
	for _, x := range d.res.Exclude {
		if !slices.ContainsFunc(slices.Concat(d.body, d.response), func(f openapi.Field) bool { return f.JSONPath == x }) {
			return fmt.Errorf("exclude %q is not a field of the create body or the read response", x)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(d.res.Map)) {
		if !used[k] {
			return fmt.Errorf("map %q is not a derived field: use a top-level field, or a scalar of an object of scalars", k)
		}
	}
	return nil
}

// deriveField adds the entries of one top-level field f, see deriveAll.
// skip holds the JSON paths of the children to leave out.
func deriveField(fields []openapi.Field, f openapi.Field, skip map[string]bool, add func(openapi.Field)) error {
	switch f.Kind {
	case openapi.Scalar, openapi.Union, openapi.Map:
		add(f)
	case openapi.Array:
		if f.Items == "object" && !isResponseLabels(fields, f.JSONPath) {
			return fmt.Errorf("%s is a list of objects: add it to exclude, or map its children with x-terraform", f.JSONPath)
		}
		add(f)
	case openapi.Object:
		for _, c := range directChildren(fields, f.JSONPath) {
			if skip[c.JSONPath] {
				continue
			}
			if c.Kind != openapi.Scalar {
				return fmt.Errorf("%s is not a scalar: add %s to exclude, or map it with x-terraform", c.JSONPath, f.JSONPath)
			}
			add(c)
		}
	}
	return nil
}

// checkNames fails when two top-level entries have one name.
func checkNames(entries []*anchoredEntry) error {
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Parent != "" {
			continue
		}
		if seen[e.Name] {
			return fmt.Errorf("attribute %q: two fields give this name, set another name with map", e.Name)
		}
		seen[e.Name] = true
	}
	return nil
}

// inferSpecValidators sets the validators of each top-level String entry that the user writes from
// the checks of its request field: enum gives one_of, pattern gives pattern, and minLength and
// maxLength give length. An entry with validators keeps them. writable maps a JSON path to the
// request field of a set_by attribute, which is not in the create body.
func inferSpecValidators(entries []*anchoredEntry, body []openapi.Field, writable map[string]openapi.Field) error {
	created := FieldIndex(body)
	for _, e := range entries {
		if e.Parent != "" || len(e.Validators) > 0 || e.ResponseOnly || e.Codec != "" {
			continue
		}
		path := e.anchors[0].jsonPath
		f, ok := created[path]
		if !ok {
			f, ok = writable[path]
		}
		if !ok || f.Kind != openapi.Scalar {
			continue
		}
		if c, err := CodecFor(f); err != nil || c.Name != tfString {
			continue
		}
		e.Validators = specValidators(f)
	}
	return nil
}

// specValidators returns the String checks of the spec of f.
func specValidators(f openapi.Field) []ValidatorConfig {
	if len(f.Enum) > 0 {
		return []ValidatorConfig{{Name: "one_of", Values: f.Enum}}
	}
	var out []ValidatorConfig
	if f.MinLength > 0 || f.MaxLength != nil {
		lo := int(f.MinLength) //nolint:gosec // a spec length fits in an int
		v := ValidatorConfig{Name: "length", Min: &lo}
		if f.MaxLength != nil {
			hi := int(*f.MaxLength) //nolint:gosec // a spec length fits in an int
			v.Max = &hi
		}
		out = append(out, v)
	}
	if f.Pattern != "" {
		out = append(out, ValidatorConfig{Name: "pattern", Values: []string{f.Pattern}})
	}
	return out
}
