package codegen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	oapicodegen "github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
)

// pathArgs builds the function parameters, the conversion lines and the
// positional arguments of <OpId>WithResponse. One function parameter per path
// param, named after it. v9 path param types are aliases of [uuid.UUID], string
// or a Go int type, so a conversion to the underlying type needs no v9 name.
// shortcut: query params are always nil; add them when a resource reads a list.
// pathParts are the generated pieces of the path parameters of an operation.
type pathParts struct {
	sig, pre, args string
}

func pathArgs(op *openapi.Operation) (pathParts, error) {
	var params []string
	var pre, args string
	query := false
	for i, p := range op.Params {
		in, name, _ := strings.Cut(p.JSONPath, ":")
		arg := Lower(GoName(name))
		switch {
		case in == "query":
			query = true
			continue
		case in != "path":
			return pathParts{}, fmt.Errorf("%s: unsupported param %s", op.TypeName, p.JSONPath)
		case p.Format == formatUUID:
			params = append(params, arg+" types.String")
			pre += fmt.Sprintf("\tp%d := tfconv.ParseUUID(%s, diags)\n", i, arg)
			args += fmt.Sprintf(", p%d", i)
		case p.Type == "integer":
			typ := "int"
			if p.Format == oapiInt32 || p.Format == "int64" {
				typ = p.Format
			}
			params = append(params, arg+" types.Int64")
			args += fmt.Sprintf(", %s(%s.ValueInt64())", typ, arg)
		case p.Type == oapiString:
			// A defined (non-alias) string type fails to compile here. v9 has 13, none on a resource path.
			params = append(params, arg+" types.String")
			args += fmt.Sprintf(", %s.ValueString()", arg)
		default:
			return pathParts{}, fmt.Errorf("%s: unsupported param %s", op.TypeName, p.JSONPath)
		}
	}
	if query {
		args += ", nil"
	}
	return pathParts{sig: strings.Join(params, ", "), pre: pre, args: args}, nil
}

// relRead is relLvalue for reading: the Go expression of a field inside a list element,
// and the nil checks of the pointers on the way. The list above the element is not in the path.
func relRead(fs map[string]openapi.Field, elemPath string, f openapi.Field, root string) (expr string, guards []string, err error) {
	rel, ok := strings.CutPrefix(f.JSONPath, elemPath+".")
	if !ok {
		return "", nil, fmt.Errorf("%s: not inside %s", f.JSONPath, elemPath)
	}
	segs := strings.Split(rel, ".")
	expr = root
	for i := range segs {
		c, ok := lookup(fs, elemPath+"."+strings.Join(segs[:i+1], "."), f.Variant)
		if !ok || !strings.Contains(c.GoPath, ".") {
			return "", nil, fmt.Errorf("%s: no field at %s", f.JSONPath, elemPath)
		}
		last := c.GoPath[strings.LastIndex(c.GoPath, "."):]
		if strings.Contains(last, "[") {
			return "", nil, fmt.Errorf("%s: path through another list", f.JSONPath)
		}
		if c.IsPointer {
			guards = append(guards, expr+last+" != nil")
		}
		expr += last
	}
	if f.IsPointer {
		return "", nil, fmt.Errorf("%s: a pointer list on the read path is not supported", f.JSONPath)
	}
	return expr, guards, nil
}

// LValue returns a pointer expression to the Go field of f. Pointer containers
// on the way are allocated with tfconv.Alloc. optParent reports such a pointer
// parent: the caller then sets the field only when the Terraform value is known.
func LValue(fs map[string]openapi.Field, f openapi.Field, root string) (expr string, optParent bool, err error) {
	segs := strings.Split(f.JSONPath, ".")
	expr = root
	for i := range segs {
		c, ok := lookup(fs, strings.Join(segs[:i+1], "."), f.Variant)
		if !ok || strings.Contains(c.GoPath, "[i]") {
			return "", false, fmt.Errorf("%s: path through a list", f.JSONPath)
		}
		expr += c.GoPath[strings.LastIndex(c.GoPath, "."):]
		if c.IsPointer && i < len(segs)-1 {
			expr = "tfconv.Alloc(&" + expr + ")"
			optParent = true
		}
		if c.IsPointer && i == len(segs)-1 && c.Kind == openapi.Array {
			return "tfconv.Alloc(&" + expr + ")", optParent, nil
		}
	}
	return "&" + expr, optParent, nil
}

// RelativeWriteTarget is LValue for a field inside a list element. elemPath is the JSON path of
// the element ("...interface[]"), and root is the Go expression of the element ("dst[i]").
// It walks only the segments below the element, so the list above it is not in the path.
func RelativeWriteTarget(fs map[string]openapi.Field, elemPath string, f openapi.Field, root string) (expr string, err error) {
	rel, ok := strings.CutPrefix(f.JSONPath, elemPath+".")
	if !ok {
		return "", fmt.Errorf("%s: not inside %s", f.JSONPath, elemPath)
	}
	segs := strings.Split(rel, ".")
	expr = root
	for i := range segs {
		c, ok := lookup(fs, elemPath+"."+strings.Join(segs[:i+1], "."), f.Variant)
		if !ok || !strings.Contains(c.GoPath, ".") {
			return "", fmt.Errorf("%s: no field at %s", f.JSONPath, elemPath)
		}
		last := c.GoPath[strings.LastIndex(c.GoPath, "."):] // the field this segment adds
		if strings.Contains(last, "[") {
			return "", fmt.Errorf("%s: path through another list", f.JSONPath)
		}
		expr += last
		if c.IsPointer && i < len(segs)-1 {
			expr = "tfconv.Alloc(&" + expr + ")"
		}
	}
	if f.IsPointer {
		return "tfconv.Alloc(&" + expr + ")", nil
	}
	return "&" + expr, nil
}

// rvalue reads a scalar from a response.
func rvalue(fs map[string]openapi.Field, f openapi.Field, root string) (string, error) {
	if len(PointerParents(fs, f, root)) > 0 {
		// shortcut: a pointer parent of a scalar needs an if/else that sets null. No pilot read field has one.
		return "", fmt.Errorf("%s: pointer parent on read path", f.JSONPath)
	}
	return root + f.GoPath, nil
}

// PointerChecks returns "x != nil" for every pointer on the path of f, and for f itself.
func PointerChecks(fs map[string]openapi.Field, f openapi.Field, root string) []string {
	return nilChecks(fs, root, strings.Split(f.JSONPath, "."), f.Variant)
}

// PointerParents is PointerChecks without the field itself: only the pointers on its path.
func PointerParents(fs map[string]openapi.Field, f openapi.Field, root string) []string {
	segs := strings.Split(f.JSONPath, ".")
	return nilChecks(fs, root, segs[:len(segs)-1], f.Variant)
}

// nilChecks returns "x != nil" for each pointer among the fields named by segs, prefixes of a JSON path.
func nilChecks(fs map[string]openapi.Field, root string, segs []string, variant string) []string {
	var checks []string
	for i := range segs {
		if c, _ := lookup(fs, strings.Join(segs[:i+1], "."), variant); c.IsPointer {
			checks = append(checks, root+c.GoPath+" != nil")
		}
	}
	return checks
}

// FieldIndex maps the JSON paths of fs to the fields. A field under a oneOf branch
// is keyed by its path and its Variant, so the branches that share a path keep one entry each.
func FieldIndex(fs []openapi.Field) map[string]openapi.Field {
	m := make(map[string]openapi.Field, len(fs))
	for _, f := range fs {
		m[variantKey(f.JSONPath, f.Variant)] = f
	}
	return m
}

// hasBranchField reports whether a field at path is in a oneOf branch.
func hasBranchField(fs map[string]openapi.Field, path string) bool {
	for _, f := range fs {
		if f.JSONPath == path && f.Variant != "" {
			return true
		}
	}
	return false
}

// variantsUnder returns the sorted, distinct Variant of the fields below elemPath, a JSON path
// of a list element. It is empty when no field under the element is in a oneOf branch.
func variantsUnder(fs map[string]openapi.Field, elemPath string) []string {
	set := map[string]bool{}
	for _, f := range fs {
		if f.Variant != "" && strings.HasPrefix(f.JSONPath, elemPath+".") {
			set[f.Variant] = true
		}
	}
	out := make([]string, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// variantKey is the FieldIndex key of a field at path under variant. An empty variant is the path.
func variantKey(path, variant string) string {
	if variant == "" {
		return path
	}
	return path + "|" + variant
}

// lookup finds the field at path for a caller in variant. The branch entry wins. Otherwise
// the shared entry at path is used, so a field outside the branches still resolves.
func lookup(fs map[string]openapi.Field, path, variant string) (openapi.Field, bool) {
	if f, ok := fs[variantKey(path, variant)]; ok {
		return f, true
	}
	f, ok := fs[path]
	return f, ok
}

// lookupField is lookup without the presence flag. It is the zero Field when path is absent.
func lookupField(fs map[string]openapi.Field, path, variant string) openapi.Field {
	f, _ := lookup(fs, path, variant)
	return f
}

// Join joins a JSON path prefix and a path. An empty prefix gives the path.
func Join(prefix, path string) string {
	if prefix == "" {
		return path
	}
	return prefix + "." + path
}

// GoName is the Go name of a Terraform or OpenAPI name.
func GoName(tf string) string { return oapicodegen.SchemaNameToTypeName(tf) }

// Lower lowers the first letter of s.
func Lower(s string) string { return strings.ToLower(s[:1]) + s[1:] }
