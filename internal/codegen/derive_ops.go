package codegen

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/getkin/kin-openapi/openapi3"
)

// deriveOps looks up the operations of a resource entry for Derive.
func deriveOps(doc *openapi3.T, config ResourceConfig) (resourceOperations, error) {
	if config.Derive != "" && config.Derive != deriveAllValue {
		return resourceOperations{}, fmt.Errorf("derive must be %s, not %q", deriveAllValue, config.Derive)
	}
	return resolveOperations(doc, config)
}

// deriveEntries runs deriveAll when the entry sets derive: all.
func deriveEntries(res resourceEntry, ops resourceOperations, entries []*anchoredEntry) ([]*anchoredEntry, error) {
	if res.Derive == "" {
		if len(res.Exclude) > 0 || len(res.Map) > 0 {
			return nil, errors.New("exclude and map need derive: all")
		}
		return entries, nil
	}
	d := deriveSpec{res: res, response: ops.read.Responses["200"]}
	if !res.DataSource {
		d.body = ops.create.Body
	}
	// The response field named as the one path parameter of the read is the id.
	if params := pathParams(ops.read); res.Parent == nil && !res.DataSource && len(params) == 1 {
		d.idParam = params[0]
	}
	return deriveAll(d, entries)
}

// deriveInput is what Derive infers from: the entries and the fields of the operations.
type deriveInput struct {
	entries                []*anchoredEntry
	body, response, update []openapi.Field
	writable               map[string]openapi.Field // the set_by fields, see setByFields
	parent                 *ParentConfig
}

// deriveInputs looks up the operations of res, collects its entries and adds the derive all
// entries. A data source sends no body. A set_by field counts as updated, since the resource
// writes it after the create.
func deriveInputs(doc *openapi3.T, res resourceEntry, config ResourceConfig) (deriveInput, error) {
	var in deriveInput
	ops, err := deriveOps(doc, config)
	if err != nil {
		return in, err
	}
	if !res.DataSource {
		in.body = ops.create.Body
	}
	in.response, in.update = ops.read.Responses["200"], ops.update.Body
	if in.entries, err = collectEntries(res.Name, in.body, in.response); err != nil {
		return in, err
	}
	if in.entries, err = deriveEntries(res, ops, in.entries); err != nil {
		return in, err
	}
	if in.writable, err = setByFields(doc, res, in.entries, in.body, in.response); err != nil {
		return in, err
	}
	in.update = slices.Concat(in.update, slices.Collect(maps.Values(in.writable)))
	if res.Parent != nil {
		in.parent, err = parentConfig(res, ops, in.entries)
	}
	return in, err
}

// setByFields returns the request field of each set_by attribute, by the JSON path of its entry.
// The field is in the body of the set_by operation: the field of the same name, or else the one
// required field. Its JSON path is the path of the entry, so the infer rules see it as updated.
func setByFields(doc *openapi3.T, res resourceEntry, entries []*anchoredEntry, body, response []openapi.Field) (map[string]openapi.Field, error) {
	out := map[string]openapi.Field{}
	for _, name := range slices.Sorted(maps.Keys(res.SetBy)) {
		i := slices.IndexFunc(entries, func(e *anchoredEntry) bool { return e.Parent == "" && e.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("set_by %q is not a top-level attribute", name)
		}
		op, err := openapi.LookupOperation(doc, res.SetBy[name])
		if err != nil {
			return nil, fmt.Errorf("set_by %q: %w", name, err)
		}
		path := entries[i].anchors[0].jsonPath
		f, err := setByField(op, path)
		if err != nil {
			return nil, fmt.Errorf("set_by %q: %w", name, err)
		}
		if _, ok := FieldIndex(body)[path]; !ok {
			if _, ok := FieldIndex(response)[path]; !ok {
				return nil, fmt.Errorf("set_by %q: %s is not in the create body or the read response", name, path)
			}
		}
		f.JSONPath = path
		out[path] = f
	}
	return out, nil
}

// setByField returns the body field of a set_by operation for the attribute at path: the top-level
// field of the same name, or else the one required top-level field.
func setByField(op *openapi.Operation, path string) (openapi.Field, error) {
	var required []openapi.Field
	for _, f := range op.Body {
		if !isTop(f) {
			continue
		}
		if f.JSONPath == path {
			return f, nil
		}
		if f.Required {
			required = append(required, f)
		}
	}
	if len(required) != 1 || required[0].Kind != openapi.Scalar {
		return openapi.Field{}, fmt.Errorf("%s: the body has no field %s and not one required scalar", op.TypeName, path)
	}
	return required[0], nil
}

// parentConfig checks the parent, which is set, of a child resource and fills its key. The key defaults to the
// last path parameter of the delete operation, when an attribute has that name.
func parentConfig(res resourceEntry, ops resourceOperations, entries []*anchoredEntry) (*ParentConfig, error) {
	p := res.Parent
	if p.Attribute == "" {
		return nil, errors.New("parent needs attribute: the attribute of the parent id")
	}
	has := func(name string) bool {
		return slices.ContainsFunc(entries, func(e *anchoredEntry) bool { return e.Parent == "" && e.Name == name })
	}
	if has(p.Attribute) {
		return nil, fmt.Errorf("parent attribute %q is also a field: exclude the field or rename it with map", p.Attribute)
	}
	if res.DataSource {
		if p.Key != "" {
			return nil, errors.New("a data source parent takes no key")
		}
		return &ParentConfig{Attribute: p.Attribute}, nil
	}
	out := *p
	if out.Key == "" {
		params := pathParams(ops.deleteOp)
		if len(params) == 0 || !has(params[len(params)-1]) {
			return nil, fmt.Errorf("parent needs key: no attribute is named as the last path parameter of %s", res.Delete)
		}
		out.Key = params[len(params)-1]
	}
	if !has(out.Key) {
		return nil, fmt.Errorf("parent key %q is not an attribute", out.Key)
	}
	return &out, nil
}

// parentAttributes returns the provider attributes of a child resource: id, which is PARENT/KEY,
// and the parent attribute. A data source has the parent attribute and id, which is the parent id.
func parentAttributes(config ResourceConfig) []AttributeConfig {
	p := config.Parent
	if p == nil {
		return nil // not a child resource
	}
	parent := AttributeConfig{
		Name: p.Attribute, ProviderOnly: true, Type: tfString, Required: true,
		Description: "The id of the parent resource.",
	}
	if !config.DataSource {
		parent.PlanModifiers = []string{"replace"}
	}
	id := AttributeConfig{Name: "id", ProviderOnly: true, Type: tfString}
	if !config.DataSource {
		id.PlanModifiers = []string{"state"}
		id.Description = "The id of the resource: the parent id and " + p.Key + ", joined by a slash."
	}
	return []AttributeConfig{id, parent}
}

// listItems returns the one top-level list of objects of a list response, such as webhooks.
func listItems(response []openapi.Field) (openapi.Field, error) {
	var found []openapi.Field
	for _, f := range response {
		if isTop(f) && f.Kind == openapi.Array && f.Items == "object" {
			found = append(found, f)
		}
	}
	if len(found) != 1 {
		return openapi.Field{}, fmt.Errorf("a list read needs one top-level list of objects in its response, got %d", len(found))
	}
	return found[0], nil
}

// reroot returns the fields of the elements of the list items, with paths relative to an element.
func reroot(response []openapi.Field, items openapi.Field) []openapi.Field {
	var out []openapi.Field
	for _, f := range response {
		rel, ok := strings.CutPrefix(f.JSONPath, items.JSONPath+"[].")
		if !ok {
			continue
		}
		f.JSONPath, f.GoPath = rel, strings.TrimPrefix(f.GoPath, items.GoPath+"[i]")
		out = append(out, f)
	}
	return out
}
