// Package codegen compiles resource mappings into Terraform Plugin Framework bindings.
package codegen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/getkin/kin-openapi/openapi3"
)

// Generate resolves a resource and renders its validated binding.
func Generate(doc *openapi3.T, pkg string, config ResourceConfig) ([]byte, error) {
	binding, err := Resolve(doc, pkg, config)
	if err != nil {
		return nil, err
	}
	src, err := Render(binding)
	if err != nil {
		return nil, err
	}
	// Some attribute kinds emit no schema flags of their own, such as the children of a plain
	// List or Set. Fail when such a kind drops validators, so a check is never lost silently.
	got, err := countValidStringCalls(src)
	if err != nil {
		return nil, err
	}
	if want := countValidators(config.Attributes); got != want {
		return nil, fmt.Errorf("%s: %d attributes set validators, but %d emit them: validators is for plain String attributes", config.Name, want, got)
	}
	return src, nil
}

// countValidStringCalls returns the number of tfconv.ValidString calls in src. It parses src,
// so the text in a string literal does not count.
func countValidStringCalls(src []byte) (int, error) {
	f, err := parser.ParseFile(token.NewFileSet(), "", src, 0)
	if err != nil {
		return 0, fmt.Errorf("parse the rendered source: %w", err)
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "ValidString" {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "tfconv" {
					n++
				}
			}
		}
		return true
	})
	return n, nil
}

// countValidators returns the number of attributes in attrs and their children that set validators.
func countValidators(attrs []AttributeConfig) int {
	n := 0
	for _, a := range attrs {
		if len(a.Validators) > 0 {
			n++
		}
		n += countValidators(a.Attributes)
	}
	return n
}

// Resolve validates mappings and lowers schema and conversion decisions to Go syntax.
// Calls must be sequential because oapi-codegen uses process-global naming state.
func Resolve(doc *openapi3.T, pkg string, config ResourceConfig) (*ResourceBinding, error) {
	if doc == nil || doc.Paths == nil {
		return nil, fmt.Errorf("%s: missing OpenAPI document", config.Name)
	}
	if err := checkExtKeys(config.Attributes); err != nil {
		return nil, fmt.Errorf("%s: %w", config.Name, err)
	}
	if err := validateConfig(pkg, config); err != nil {
		return nil, fmt.Errorf("%s: %w", config.Name, err)
	}
	binding, err := resolveResource(doc, pkg, config)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", config.Name, err)
	}
	return binding, nil
}

func resolveResource(doc *openapi3.T, pkg string, config ResourceConfig) (*ResourceBinding, error) {
	operations, err := resolveOperations(doc, config)
	if err != nil {
		return nil, err
	}
	r := &resolver{doc: doc, res: config, body: FieldIndex(operations.create.Body), resp: FieldIndex(operations.read.Responses["200"]), root: "r.JSON200"}
	if operations.list != nil {
		r.root += operations.list.GoPath + "[i]"
	}
	if config.Update != "" {
		r.upd = FieldIndex(operations.update.Body)
	}
	if err := r.validateReferences(); err != nil {
		return nil, err
	}
	parts, err := r.attrs(config.Attributes, "")
	if err != nil {
		return nil, err
	}
	binding, err := r.lowerBinding(pkg, operations, parts)
	if err != nil {
		return nil, err
	}
	if binding.Lifecycle, err = r.lifecycle(binding, operations); err != nil {
		return nil, err
	}
	for _, a := range config.Attributes {
		if a.Collection == nil {
			continue
		}
		if collectionGlue == nil {
			return nil, fmt.Errorf("attribute %q: collection needs a generator extension: import internal/codegen/serverext", a.Name)
		}
		src, err := collectionGlue(doc, config, a)
		if err != nil {
			return nil, fmt.Errorf("attribute %q: %w", a.Name, err)
		}
		decls, err := parseDeclarations(binding.positions, src)
		if err != nil {
			return nil, fmt.Errorf("attribute %q: %w", a.Name, err)
		}
		binding.Collections = append(binding.Collections, decls...)
		binding.Indexed = binding.Indexed || a.Collection.Key != ""
	}
	return binding, nil
}

type resourceOperations struct {
	create, read, update, deleteOp *openapi.Operation
	// list is the list of the read response that has the resource, for a child resource whose read
	// lists all children. The fields of read.Responses["200"] are then relative to a list element.
	list *openapi.Field
}

func resolveOperations(doc *openapi3.T, config ResourceConfig) (resourceOperations, error) {
	var operations resourceOperations
	var err error
	operations.create, err = openapi.LookupOperation(doc, config.Create)
	if err != nil {
		return operations, fmt.Errorf("create operation: %w", err)
	}
	operations.read, err = openapi.LookupOperation(doc, config.Read)
	if err != nil {
		return operations, fmt.Errorf("read operation: %w", err)
	}
	if _, ok := operations.read.Responses["200"]; !ok {
		return operations, fmt.Errorf("read operation %s needs a JSON 200 response", config.Read)
	}
	operations.deleteOp, err = optionalOperation(doc, config.Delete, "delete")
	if err != nil {
		return operations, err
	}
	operations.update, err = optionalOperation(doc, config.Update, "update")
	if err != nil || config.Parent == nil || len(pathParams(operations.read)) >= len(pathParams(operations.deleteOp)) {
		return operations, err
	}
	// The read has no path parameter for the key, so it lists the children of the parent.
	items, err := listItems(operations.read.Responses["200"])
	if err != nil {
		return operations, fmt.Errorf("read operation %s: %w", config.Read, err)
	}
	if items.IsPointer {
		// shortcut: the registry lists are not pointers. Add a nil check when a list is.
		return operations, fmt.Errorf("read operation %s: the list %s is a pointer", config.Read, items.JSONPath)
	}
	operations.read.Responses["200"] = reroot(operations.read.Responses["200"], items)
	operations.list = &items
	return operations, nil
}

func optionalOperation(doc *openapi3.T, id, role string) (*openapi.Operation, error) {
	if id == "" {
		return &openapi.Operation{}, nil
	}
	op, err := openapi.LookupOperation(doc, id)
	if err != nil {
		return nil, fmt.Errorf("%s operation: %w", role, err)
	}
	return op, nil
}

// Local builders are discarded after lowering. They never cross the Render boundary.
type resolver struct {
	doc        *openapi3.T
	res        ResourceConfig
	body, resp map[string]openapi.Field
	upd        map[string]openapi.Field
	updTo      strings.Builder
	models     strings.Builder
	to, from   strings.Builder
	blocks     strings.Builder
	matchPre   strings.Builder
	element    *elementContext
	variant    string // oneOf branch of the list element this resolver walks, or ""
	root       string // the Go expression of the read response, such as r.JSON200
}

// lookupOp looks up the operation with ID id.
func (g *resolver) lookupOp(id string) (*openapi.Operation, error) {
	op, err := openapi.LookupOperation(g.doc, id)
	if err != nil {
		return nil, fmt.Errorf("operation %s: %w", id, err)
	}
	return op, nil
}

// bodyAt returns the create body field at path for this resolver's oneOf branch.
func (g *resolver) bodyAt(path string) (openapi.Field, bool) {
	return lookup(g.body, path, g.variant)
}

// bodyField is bodyAt without the presence flag. It is the zero Field when path is absent.
func (g *resolver) bodyField(path string) openapi.Field {
	f, _ := g.bodyAt(path)
	return f
}

// elementContext belongs to one collection, not the resource traversal.
type elementContext struct {
	name, index       string
	to, from, literal strings.Builder
}

type attrParts struct {
	fields, types, schema, blocks string
}

type attrBuilders struct {
	fields, types, schema, blocks *strings.Builder
}

type nestedIn struct {
	a      AttributeConfig
	prefix string
	f, rf  openapi.Field
	p      presence
}
