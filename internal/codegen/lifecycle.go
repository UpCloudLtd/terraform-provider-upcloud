package codegen

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"maps"
	"slices"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// lifecycleDefault is the lifecycle value that generates the resource with internal/crud.
const lifecycleDefault = "default"

// lifecycle emits the create and update calls and NewResource of a resource with lifecycle default.
// The resource needs update and delete operations, an id attribute in the create response, and
// one path parameter, the id, on the read, update and delete operations.
func (r *resolver) lifecycle(binding *ResourceBinding, ops resourceOperations) ([]ast.Decl, error) {
	res := r.res
	if res.Derive != "" {
		return r.derivedLifecycle(binding, ops)
	}
	switch {
	case res.Lifecycle == "" && res.BeforeCreate == "" && res.BeforeDelete == "" && res.AfterDelete == "" && !res.RetryBusy && res.IDFrom == "" && !res.UpdateAsCreate && len(res.DeleteEmpty) == 0:
		return nil, nil
	case res.Lifecycle != lifecycleDefault:
		return nil, fmt.Errorf("lifecycle must be %s, not %q", lifecycleDefault, res.Lifecycle)
	case res.Update == "" || res.Delete == "":
		return nil, errors.New("lifecycle default needs update and delete operations")
	case res.UpdateAsCreate && res.Update != res.Create:
		return nil, errors.New("update_as_create needs the update operation to equal the create operation")
	case len(res.DeleteEmpty) > 0 && res.Delete != res.Create:
		return nil, errors.New("delete_empty needs the delete operation to equal the create operation")
	case len(binding.Read.Params) != 1 || len(binding.Delete.Params) != 1:
		return nil, errors.New("lifecycle default needs one path parameter, the id, on read and delete")
	}
	idFrom, err := r.idFrom(ops.create)
	if err != nil {
		return nil, err
	}
	upd, err := pathArgs(ops.update)
	if err != nil {
		return nil, err
	}
	param, _, ok := strings.Cut(upd.sig, " ")
	if !ok || strings.Contains(upd.sig, ",") {
		return nil, errors.New("lifecycle default needs one path parameter, the id, on update")
	}
	name, model := binding.Name, binding.ModelName
	beforeDelete := ""
	if res.BeforeDelete != "" {
		beforeDelete = ", BeforeDelete: " + res.BeforeDelete
	}
	beforeCreate := ""
	if res.BeforeCreate != "" {
		beforeCreate = ", BeforeCreate: " + res.BeforeCreate
	}
	afterDelete := ""
	if res.AfterDelete != "" {
		afterDelete = ", AfterDelete: " + res.AfterDelete
	}
	createPre, createArgs, err := r.createPath(ops.create)
	if err != nil {
		return nil, err
	}
	updateBody := "BuildUpdate" + name + "Request(ctx, m, prior, diags)"
	if res.UpdateAsCreate {
		updateBody = binding.Create.FunctionName + "(ctx, m, diags)"
	}
	createCall := retryCall(ops.create.TypeName, createArgs+", body", res.RetryBusy)
	updateCall := retryCall(ops.update.TypeName, upd.args+", body", res.RetryBusy)
	src := fmt.Sprintf(lifecycleSrc, name, model, binding.Create.FunctionName, ops.create.TypeName, res.Create, idFrom,
		updateBody, param, upd.pre, ops.update.TypeName, upd.args, res.Update, res.Name, beforeDelete, createArgs, createPre,
		createCall, updateCall, beforeCreate, afterDelete)
	return parseDeclarations(binding.positions, src)
}

// lifecycleSrc is the source that lifecycle fills.
const lifecycleSrc = `
// Create%[1]s sends the create request and sets the id of m. It returns false after an error.
func Create%[1]s(ctx context.Context, c *upcloud.ClientWithResponses, m *%[2]s, diags *diag.Diagnostics) bool {
	body := %[3]s(ctx, m, diags)
%[16]s	if diags.HasError() {
		return false
	}
	r, err := %[17]s
	if err != nil {
		diags.AddError(%[5]q, err.Error())
		return false
	}
	%[6]s
	return true
}

// Update%[1]s sends the fields of m that differ from prior.
func Update%[1]s(ctx context.Context, c *upcloud.ClientWithResponses, m, prior *%[2]s, diags *diag.Diagnostics) bool {
	body := %[7]s
	%[8]s := m.Id
%[9]s	if diags.HasError() {
		return false
	}
	r, err := %[18]s
	if err != nil {
		diags.AddError(%[12]q, err.Error())
		return false
	}
	if status := r.StatusCode(); status < 200 || status > 299 {
		diags.AddError(%[12]q, fmt.Sprintf("HTTP %%d: %%s", status, r.Body))
		return false
	}
	return true
}

// NewResource returns the %[13]s resource. internal/crud runs its lifecycle.
func NewResource() resource.Resource {
	return crud.New(crud.Ops[%[2]s]{
		Type: %[13]q, Schema: %[1]sSchema, ID: func(m *%[2]s) types.String { return m.Id },
		Create: Create%[1]s, Read: Read%[1]s, Update: Update%[1]s, Delete: Delete%[1]s%[14]s%[19]s%[20]s,
	})
}
`

func retryCall(operation, args string, enabled bool) string {
	call := fmt.Sprintf("c.%sWithResponse(ctx%s)", operation, args)
	if !enabled {
		return call
	}
	return fmt.Sprintf(
		"retryBusy(ctx, func(ctx context.Context) (*upcloud.%[1]sResp, error) { return c.%[1]sWithResponse(ctx%[2]s) }, func(r *upcloud.%[1]sResp) []byte { return r.Body })",
		operation, args,
	)
}

// idFrom returns the statements that set m.Id. With id_from, they check the create status and copy
// the named attribute. Without it, the create response gives the id.
func (r *resolver) idFrom(create *openapi.Operation) (string, error) {
	if r.res.IDFrom == "" {
		return r.createID(create)
	}
	i := slices.IndexFunc(r.res.Attributes, func(a AttributeConfig) bool { return a.Name == r.res.IDFrom })
	if i < 0 || (r.res.Attributes[i].Type != "" && r.res.Attributes[i].Type != tfString) {
		return "", fmt.Errorf("id_from %q is not a String attribute of %s", r.res.IDFrom, r.res.Name)
	}
	if !slices.ContainsFunc(r.res.Attributes, func(a AttributeConfig) bool { return a.Name == "id" }) {
		return "", errors.New("lifecycle default needs an id attribute, also with id_from")
	}
	return fmt.Sprintf("if status := r.StatusCode(); status < 200 || status > 299 {\n\t\tdiags.AddError(%q, fmt.Sprintf(\"HTTP %%d: %%s\", status, r.Body))\n\t\treturn false\n\t}\n\tm.Id = m.%s",
		r.res.Create, GoName(r.res.IDFrom)), nil
}

// createPath returns the path parameter lines and call arguments of the create operation. The
// id attribute gives the path parameter, so the operation has at most one.
func (r *resolver) createPath(create *openapi.Operation) (pre, args string, err error) {
	if len(create.Params) == 0 {
		return "", "", nil
	}
	parts, err := pathArgs(create)
	if err != nil {
		return "", "", err
	}
	if parts.sig == "" {
		return "", parts.args, nil // query parameters only
	}
	if r.res.IDFrom == "" || strings.Contains(parts.sig, ",") {
		return "", "", fmt.Errorf("lifecycle default: %s needs one path parameter and id_from", r.res.Create)
	}
	param, _, _ := strings.Cut(parts.sig, " ")
	return fmt.Sprintf("\t%s := m.%s\n%s", param, GoName(r.res.IDFrom), parts.pre), parts.args, nil
}

// createID returns the statements that check the create response and set m.Id from it.
// The response is the first 2xx JSON response that has the response field of the id attribute.
func (r *resolver) createID(create *openapi.Operation) (string, error) {
	check, id, err := r.createFrom(create, "id")
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("lifecycle default: no 2xx response of %s has %s", r.res.Create, r.idPath())
	}
	return check + "m.Id = " + id, nil
}

// idPath returns the response path of the id attribute, or "id" without one.
func (r *resolver) idPath() string {
	if i := slices.IndexFunc(r.res.Attributes, func(a AttributeConfig) bool { return a.Name == "id" }); i >= 0 {
		return r.res.Attributes[i].respPath()
	}
	return "id"
}

// createFrom returns the check of the create response and the expression of the attribute name
// in it. The response is the first 2xx JSON response that has the response field of the attribute.
// expr is "" when no response has it.
func (r *resolver) createFrom(create *openapi.Operation, name string) (check, expr string, err error) {
	i := slices.IndexFunc(r.res.Attributes, func(a AttributeConfig) bool { return a.Name == name })
	if i < 0 || r.res.Attributes[i].ProviderOnly {
		return "", "", fmt.Errorf("lifecycle default needs an %s attribute from the API", name)
	}
	a := r.res.Attributes[i]
	for _, code := range slices.Sorted(maps.Keys(create.Responses)) {
		if !strings.HasPrefix(code, "2") {
			continue
		}
		f, ok := FieldIndex(create.Responses[code])[a.respPath()]
		if !ok {
			continue
		}
		c, err := CodecFor(f)
		if err != nil {
			return "", "", err
		}
		src := "r.JSON" + code
		guard := append([]string{src + " == nil"}, negate(PointerChecks(FieldIndex(create.Responses[code]), f, src))...)
		return fmt.Sprintf("if %s {\n\t\tdiags.AddError(%q, fmt.Sprintf(\"HTTP %%d: %%s\", r.StatusCode(), r.Body))\n\t\treturn false\n\t}\n\t",
			strings.Join(guard, " || "), r.res.Create), fromCall(c, f, f, presence{resp: true}, src+f.GoPath), nil
	}
	return "", "", nil
}

// negate turns "x != nil" checks into "x == nil".
func negate(checks []string) []string {
	out := make([]string, len(checks))
	for i, c := range checks {
		out[i] = strings.Replace(c, " != nil", " == nil", 1)
	}
	return out
}

// inRequest reports whether a create body field is at path or below it.
func inRequest(body []openapi.Field, path string) bool {
	for _, f := range body {
		if f.JSONPath == path || strings.HasPrefix(f.JSONPath, path+".") || strings.HasPrefix(f.JSONPath, path+"[]") {
			return true
		}
	}
	return false
}

// emptyDelete makes the delete call send the create body, with each named list block empty.
func (r *resolver) emptyDelete(binding *ResourceBinding, create *openapi.Operation, call *CallBinding) error {
	var src strings.Builder
	fmt.Fprintf(&src, "var m %s\n", binding.ModelName)
	for _, name := range r.res.DeleteEmpty {
		i := slices.IndexFunc(r.res.Attributes, func(a AttributeConfig) bool { return a.Name == name })
		if i < 0 || r.res.Attributes[i].Block != blockList || !inRequest(create.Body, r.res.Attributes[i].Path) {
			return fmt.Errorf("delete_empty %q is not a list block in the create request of %s", name, r.res.Name)
		}
		fmt.Fprintf(&src, "m.%s = tfconv.EmptyList(%s%sModel{}.AttrTypes())\n", GoName(name), binding.Name, GoName(name))
	}
	fmt.Fprintf(&src, "body := %s(ctx, &m, diags)\n", binding.Create.FunctionName)
	stmts, err := parseStatements(binding.positions, src.String())
	if err != nil {
		return err
	}
	arg, err := parser.ParseExpr("body")
	if err != nil {
		return fmt.Errorf("lower delete body: %w", err)
	}
	call.Prepare = append(call.Prepare, stmts...)
	call.Args = append(call.Args, arg)
	return nil
}
