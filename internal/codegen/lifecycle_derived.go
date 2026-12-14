package codegen

import (
	"errors"
	"fmt"
	"go/ast"
	"maps"
	"slices"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// derivedLifecycle emits the lifecycle of a resource with derive all: a resource that internal/crud
// runs, or a data source. A resource may have a parent, no update operation, set_by operations and
// wait workflows. The id is the read path parameter, or PARENT/KEY for a child resource.
func (r *resolver) derivedLifecycle(binding *ResourceBinding, ops resourceOperations) ([]ast.Decl, error) {
	res := r.res
	switch {
	case res.Lifecycle != "" && res.Lifecycle != lifecycleDefault:
		return nil, fmt.Errorf("lifecycle must be %s, not %q", lifecycleDefault, res.Lifecycle)
	case res.BeforeDelete != "" || res.IDFrom != "" || res.UpdateAsCreate || len(res.DeleteEmpty) > 0:
		return nil, errors.New("derive all takes no before_delete, id_from, update_as_create or delete_empty")
	case res.DataSource && (res.BeforeCreate != "" || res.AfterDelete != "" || res.RetryBusy):
		return nil, errors.New("derive all data source takes no lifecycle hooks or retry_busy")
	case res.DataSource:
		return r.dataSource(binding, ops)
	case res.Delete == "":
		return nil, errors.New("derive all needs a delete operation")
	}
	name, model := binding.Name, binding.ModelName
	var src strings.Builder
	create, err := r.derivedCreate(binding, ops.create)
	if err != nil {
		return nil, err
	}
	src.WriteString(create)
	read, del := "Read"+name, "Delete"+name
	if res.Parent != nil {
		read, del = "read"+name, "delete"+name
		fmt.Fprintf(&src, childWrappers, name, model, GoName(res.Parent.Attribute))
	}
	update := ""
	if res.Update != "" {
		update = ", Update: Update" + name
		bind, parts, err := r.idBind(ops.update, "m.Id")
		if err != nil {
			return nil, err
		}
		call := retryCall(ops.update.TypeName, parts.args+", body", res.RetryBusy)
		fmt.Fprintf(&src, derivedUpdate, name, model, bind+parts.pre, ops.update.TypeName, parts.args, res.Update, call)
	}
	setBy, err := r.setBy(&src, binding)
	if err != nil {
		return nil, err
	}
	writeOnly, err := r.writeOnly(&src, binding)
	if err != nil {
		return nil, err
	}
	wait, err := r.waits(ops.deleteOp)
	if err != nil {
		return nil, err
	}
	binding.Workflows = binding.Workflows || wait != ""
	beforeCreate := ""
	if res.BeforeCreate != "" {
		beforeCreate = ", BeforeCreate: " + res.BeforeCreate
	}
	afterDelete := ""
	if res.AfterDelete != "" {
		afterDelete = ", AfterDelete: " + res.AfterDelete
	}
	fmt.Fprintf(&src, `
// New%[1]sResource returns the %[3]s resource. internal/crud runs its lifecycle.
func New%[1]sResource() resource.Resource {
	return crud.New(crud.Ops[%[2]s]{
		Type: %[3]q, Schema: %[1]sSchema, ID: func(m *%[2]s) types.String { return m.Id },
		Create: Create%[1]s, Read: %[4]s%[5]s, Delete: %[6]s%[7]s%[8]s%[9]s%[10]s%[11]s,
	})
}
`, name, model, res.Name, read, update, del, setBy, wait, writeOnly, beforeCreate, afterDelete)
	return parseDeclarations(binding.positions, src.String())
}

// childWrappers are the read and delete of a child resource: they split the id PARENT/KEY.
// The read sets the parent attribute, so an import sets it.
const childWrappers = `
func read%[1]s(ctx context.Context, c *upcloud.ClientWithResponses, id types.String, m *%[2]s, diags *diag.Diagnostics) bool {
	parent, key := tfconv.SplitID(id, diags)
	if diags.HasError() {
		return false
	}
	m.%[3]s = parent
	return Read%[1]s(ctx, c, parent, key, m, diags)
}

func delete%[1]s(ctx context.Context, c *upcloud.ClientWithResponses, id types.String, diags *diag.Diagnostics) bool {
	parent, key := tfconv.SplitID(id, diags)
	if diags.HasError() {
		return false
	}
	return Delete%[1]s(ctx, c, parent, key, diags)
}
`

// derivedUpdate is the update call of a derived resource.
const derivedUpdate = `
// Update%[1]s sends the fields of m that differ from prior. It sends nothing when none differ.
func Update%[1]s(ctx context.Context, c *upcloud.ClientWithResponses, m, prior *%[2]s, diags *diag.Diagnostics) bool {
	body := BuildUpdate%[1]sRequest(ctx, m, prior, diags)
%[3]s	if diags.HasError() || tfconv.EmptyBody(body) {
		return false
	}
	r, err := %[7]s
	if err != nil {
		diags.AddError(%[6]q, err.Error())
		return false
	}
	if status := r.StatusCode(); status < 200 || status > 299 {
		diags.AddError(%[6]q, fmt.Sprintf("HTTP %%d: %%s", status, r.Body))
		return false
	}
	return true
}
`

// derivedCreate returns the create call. A child resource sends the parent attribute as the path
// parameter, and its id joins the parent and the key. The create response gives the key when it
// has it, else the attribute does.
func (r *resolver) derivedCreate(binding *ResourceBinding, create *openapi.Operation) (string, error) {
	parts, err := pathArgs(create)
	if err != nil {
		return "", err
	}
	params := paramNames(parts)
	var pre, id string
	switch p := r.res.Parent; {
	case p == nil && len(params) == 0:
		if id, err = r.createID(create); err != nil {
			return "", err
		}
	case p != nil && len(params) == 1:
		pre = fmt.Sprintf("\t%s := m.%s\n%s", params[0], GoName(p.Attribute), parts.pre)
		check, key, err := r.createFrom(create, p.Key)
		if err != nil {
			return "", err
		}
		if key == "" {
			check = fmt.Sprintf("if status := r.StatusCode(); status < 200 || status > 299 {\n\t\tdiags.AddError(%q, fmt.Sprintf(\"HTTP %%d: %%s\", status, r.Body))\n\t\treturn false\n\t}\n\t", r.res.Create)
			key = "m." + GoName(p.Key)
		}
		id = fmt.Sprintf("%sm.Id = tfconv.JoinID(m.%s, %s)", check, GoName(p.Attribute), key)
	default:
		return "", fmt.Errorf("%s has %d path parameters: a resource needs none, a child resource one, the parent id", r.res.Create, len(params))
	}
	call := retryCall(create.TypeName, parts.args+", body", r.res.RetryBusy)
	return fmt.Sprintf(`
// Create%[1]s sends the create request and sets the id of m. It returns false after an error.
func Create%[1]s(ctx context.Context, c *upcloud.ClientWithResponses, m *%[2]s, diags *diag.Diagnostics) bool {
	body := %[3]s(ctx, m, diags)
%[4]s	if diags.HasError() {
		return false
	}
	r, err := %[9]s
	if err != nil {
		diags.AddError(%[7]q, err.Error())
		return false
	}
	%[8]s
	return true
}
`, binding.Name, binding.ModelName, binding.Create.FunctionName, pre, create.TypeName, parts.args, r.res.Create, id, call), nil
}

// paramNames returns the Go names of the path parameters in parts, such as uuid and peeringUuid.
func paramNames(parts pathParts) []string {
	var out []string
	for p := range strings.SplitSeq(parts.sig, ", ") {
		if name, _, ok := strings.Cut(p, " "); ok {
			out = append(out, name)
		}
	}
	return out
}

// idBind returns the statement that sets the path parameters of op from the id expression, and
// the path parts of op. A resource has one parameter, the id. A child resource has two, the parent
// id and the key, which the id joins.
func (r *resolver) idBind(op *openapi.Operation, id string) (string, pathParts, error) {
	parts, err := pathArgs(op)
	if err != nil {
		return "", parts, err
	}
	params := paramNames(parts)
	switch {
	case r.res.Parent == nil && len(params) == 1:
		return fmt.Sprintf("\t%s := %s\n", params[0], id), parts, nil
	case r.res.Parent != nil && len(params) == 2:
		return fmt.Sprintf("\t%s, %s := tfconv.SplitID(%s, diags)\n", params[0], params[1], id), parts, nil
	}
	return "", parts, fmt.Errorf("%s has %d path parameters: a resource needs one, the id, and a child resource two, the parent id and the key", op.TypeName, len(params))
}

// setBy emits SetBy<Name>, which sends each set_by attribute through its operation, and returns
// the Ops field. An attribute outside the create body is sent after the create when it is known.
// Any set_by attribute is sent on update when it changed.
func (r *resolver) setBy(src *strings.Builder, binding *ResourceBinding) (string, error) {
	if len(r.res.SetBy) == 0 {
		return "", nil
	}
	fmt.Fprintf(src, "\n// SetBy%[1]s sends the attributes that have their own operations. prior is nil after a create.\n"+
		"// It reports whether it sent a request.\nfunc SetBy%[1]s(ctx context.Context, c *upcloud.ClientWithResponses, m, prior *%[2]s, diags *diag.Diagnostics) bool {\n\tsent := false\n",
		binding.Name, binding.ModelName)
	for _, attr := range slices.Sorted(maps.Keys(r.res.SetBy)) {
		opID := r.res.SetBy[attr]
		i := slices.IndexFunc(r.res.Attributes, func(a AttributeConfig) bool {
			return (a.Name == attr || a.WriteOnly && a.Name == attr+"_wo") && !a.ProviderOnly
		})
		if i < 0 {
			return "", fmt.Errorf("set_by %q is not an attribute", attr)
		}
		a := r.res.Attributes[i]
		op, err := r.lookupOp(opID)
		if err != nil {
			return "", fmt.Errorf("set_by %q: %w", attr, err)
		}
		f, err := setByField(op, a.Path)
		if err != nil {
			return "", fmt.Errorf("set_by %q: %w", attr, err)
		}
		c, err := CodecFor(f)
		if err != nil {
			return "", err
		}
		lhs, _, err := LValue(FieldIndex(op.Body), f, "b")
		if err != nil {
			return "", err
		}
		bind, parts, err := r.idBind(op, "m.Id")
		if err != nil {
			return "", err
		}
		name := GoName(a.Name)
		cond := r.setByCond(a, name)
		call := retryCall(op.TypeName, parts.args+", b", r.res.RetryBusy)
		fmt.Fprintf(src, `	if %[1]s {
		var b upcloud.%[2]sJSONRequestBody
		%[3]s
%[4]s		if diags.HasError() {
			return sent
		}
		r, err := %[7]s
		if err != nil {
			diags.AddError(%[6]q, err.Error())
			return sent
		}
		if status := r.StatusCode(); status < 200 || status > 299 {
			diags.AddError(%[6]q, fmt.Sprintf("HTTP %%d: %%s", status, r.Body))
			return sent
		}
		sent = true
	}
`, cond, op.TypeName, SetCall(c.Name, f, lhs, "m."+name), bind+parts.pre, parts.args, opID, call)
	}
	src.WriteString("\treturn sent\n}\n")
	return ", SetBy: SetBy" + binding.Name, nil
}

// setByCond is the condition that sends a set_by attribute. A write-only attribute sends when its version changes.
func (r *resolver) setByCond(a AttributeConfig, name string) string {
	if a.WriteOnly {
		// The write-only value is null in the state, so a change shows in its version.
		return fmt.Sprintf("prior != nil && tfconv.Known(m.%[1]sVersion) && !m.%[1]sVersion.Equal(prior.%[1]sVersion)", name)
	}
	if _, inBody := r.bodyAt(a.Path); inBody {
		return fmt.Sprintf("prior != nil && tfconv.Known(m.%[1]s) && !m.%[1]s.Equal(prior.%[1]s)", name)
	}
	return fmt.Sprintf("tfconv.Known(m.%[1]s) && (prior == nil || !m.%[1]s.Equal(prior.%[1]s))", name)
}

// writeOnly emits the load and clear functions of the write-only attributes, and returns the Ops field.
// shortcut: string attributes only. A write-only int or bool fails to build, add a codec when an API needs one.
func (r *resolver) writeOnly(src *strings.Builder, binding *ResourceBinding) (string, error) {
	var loads, clears strings.Builder
	for _, a := range r.res.Attributes {
		if !a.WriteOnly {
			continue
		}
		name := GoName(a.Name)
		fmt.Fprintf(&loads, "\tdiags.Append(cfg.GetAttribute(ctx, path.Root(%q), &m.%s)...)\n", a.Name, name)
		fmt.Fprintf(&clears, "\tm.%s = types.StringNull()\n", name)
	}
	if loads.Len() == 0 {
		return "", nil
	}
	binding.HasWriteOnly = true
	fmt.Fprintf(src, "\n// loadWriteOnly%[1]s copies the write-only values from the config. They are sent, never stored.\n"+
		"func loadWriteOnly%[1]s(ctx context.Context, cfg tfsdk.Config, m *%[2]s, diags *diag.Diagnostics) {\n%[3]s}\n"+
		"\n// clearWriteOnly%[1]s sets the write-only values to null, so the state never holds them.\n"+
		"func clearWriteOnly%[1]s(m *%[2]s) {\n%[4]s}\n",
		binding.Name, binding.ModelName, loads.String(), clears.String())
	return fmt.Sprintf(", WriteOnly: &crud.WriteOnly[%[2]s]{Load: loadWriteOnly%[1]s, Clear: clearWriteOnly%[1]s}", binding.Name, binding.ModelName), nil
}

// waits returns the Wait field of the Ops: the workflows and their inputs. The inputs are the
// path parameters of the delete operation, by their API names, from the id.
func (r *resolver) waits(del *openapi.Operation) (string, error) {
	w := r.res.Wait
	if w == (WaitConfig{}) {
		return "", nil
	}
	if w.Update != "" && r.res.Update == "" && len(r.res.SetBy) == 0 {
		return "", errors.New("wait update needs an update operation or set_by")
	}
	bind, _, err := r.idBind(del, "id")
	if err != nil {
		return "", err
	}
	var inputs []string
	for _, p := range pathParams(del) {
		inputs = append(inputs, fmt.Sprintf("%q: %s.ValueString()", p, Lower(GoName(p))))
	}
	var fields []string
	for _, f := range []struct{ name, wf string }{{"Create", w.Create}, {"Update", w.Update}, {"Delete", w.Delete}} {
		if f.wf != "" {
			fields = append(fields, fmt.Sprintf("%s: workflows.%s", f.name, GoName(f.wf)))
		}
	}
	return fmt.Sprintf(",\n\t\tWait: crud.Waits{%s, Inputs: func(id types.String, diags *diag.Diagnostics) map[string]any {\n%s\t\t\treturn map[string]any{%s}\n\t\t}}",
		strings.Join(fields, ", "), bind, strings.Join(inputs, ", ")), nil
}

// dataSource emits the read wrapper and the factory of a data source or ephemeral resource. The parent attribute
// gives the one path parameter of the read, and the id.
func (r *resolver) dataSource(binding *ResourceBinding, ops resourceOperations) ([]ast.Decl, error) {
	p := r.res.Parent
	if p == nil || len(pathParams(ops.read)) != 1 || r.res.Update != "" || r.res.Delete != "" || len(r.res.SetBy) > 0 || r.res.Wait != (WaitConfig{}) {
		return nil, errors.New("a data source needs parent and a read with one path parameter, and takes no update, delete, set_by or wait")
	}
	factory := fmt.Sprintf(`// New%[1]sDataSource returns the %[3]s data source.
func New%[1]sDataSource() datasource.DataSource {
	return crud.NewDataSource(crud.DataOps[%[2]s]{Type: %[3]q, Schema: %[1]sSchema, Read: read%[1]s})
}
`, binding.Name, binding.ModelName, r.res.Name)
	if r.res.Ephemeral {
		factory = fmt.Sprintf(`// New%[1]sEphemeralResource returns the %[3]s ephemeral resource.
func New%[1]sEphemeralResource() ephemeral.EphemeralResource {
	return crud.NewEphemeral(crud.EphemeralOps[%[2]s]{Type: %[3]q, Schema: %[1]sSchema, Read: read%[1]s})
}
`, binding.Name, binding.ModelName, r.res.Name)
	}
	src := fmt.Sprintf(`
func read%[1]s(ctx context.Context, c *upcloud.ClientWithResponses, m *%[2]s, diags *diag.Diagnostics) bool {
	m.Id = m.%[4]s
	return Read%[1]s(ctx, c, m.%[4]s, m, diags)
}

%[5]s`, binding.Name, binding.ModelName, r.res.Name, GoName(p.Attribute), factory)
	return parseDeclarations(binding.positions, src)
}
