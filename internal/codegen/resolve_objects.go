package codegen

import (
	"fmt"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// object emits one object as a one-element block, e.g. login_user as login. Children are
// scalars. A child's response_path is an absolute JSON path: the response often keeps the field
// outside the object, as login_user.username is read as server.username. The model field goes into fields.
// The read gives one element only when the prior model or the response has the object.
// objectChildTo emits the create conversion of one object child into the element.
func (g *resolver) objectChildTo(bf openapi.Field, field string, cd Codec, to *strings.Builder) error {
	isList := cd.Name == codecStringList // a list child is a list of strings, see objectChild
	lhs, optParent, err := LValue(g.body, bf, "b")
	if err != nil {
		return err
	}
	line := SetCall(cd.Name, bf, lhs, "e[0]."+field)
	guard := ""
	if isList {
		// lhs allocates the parent when it is evaluated, so test the list before the line runs.
		line = fmt.Sprintf("tfconv.SetStringList(ctx, %s, e[0].%s, diags)", lhs, field)
		guard = "tfconv.HasElements"
	} else if optParent {
		guard = "tfconv.Known"
	}
	if guard != "" {
		line = fmt.Sprintf("if %s(e[0].%s) {\n\t\t\t\t%s\n\t\t\t}", guard, field, line)
	}
	fmt.Fprintf(to, "\t\t\t%s\n", line)
	return nil
}

// objectChildModel writes the model field, the attribute type and the schema attribute of one object child.
func objectChildModel(field, name string, cd Codec, flags string, mf, types, schemaAttrs *strings.Builder) {
	fmt.Fprintf(mf, "\t%s types.%s `tfsdk:%q`\n", field, cd.TF, name)
	if cd.Name == codecStringList {
		fmt.Fprintf(types, "%q: types.ListType{ElemType: types.StringType},", name)
		fmt.Fprintf(schemaAttrs, "\t\t%q: schema.ListAttribute{ElementType: types.StringType, %s},\n", name, flags)
		return
	}
	fmt.Fprintf(types, "%q: types.%sType,", name, cd.TF)
	fmt.Fprintf(schemaAttrs, "\t\t%q: schema.%sAttribute{%s},\n", name, cd.TF, flags)
}

// objectChildSource checks a child against the request and the response, and returns its source field and codec.
// A list child is a list of strings, such as ssh_keys.ssh_key. It is sent only, not read back.
func objectChildSource(a, c AttributeConfig, bf, rf openapi.Field, p presence) (objectChildInfo, error) {
	src := rf
	if p.body {
		src = bf
	}
	isList := src.Kind == openapi.Array
	if isList && (src.Items != oapiString || p.resp) {
		return objectChildInfo{}, fmt.Errorf("%s.%s: a list child must be a request-only list of strings", a.Name, c.Name)
	}
	if !isList && src.Kind != openapi.Scalar && src.Kind != openapi.Union {
		return objectChildInfo{}, fmt.Errorf("%s.%s: object children must be scalars or lists of strings", a.Name, c.Name)
	}
	if isList {
		return objectChildInfo{src: src, cd: Codec{TF: "List", Name: codecStringList}}, nil
	}
	cd, err := CodecFor(src)
	return objectChildInfo{src: src, cd: cd}, err
}

// objectChildInfo is the source field and the codec of an object child.
type objectChildInfo struct {
	src openapi.Field
	cd  Codec
}

// objectChildFlags returns the schema flags of an object child: its base flags, default and sensitive, and description.
func (g *resolver) objectChildFlags(f openapi.Field, c AttributeConfig, src openapi.Field, cd Codec, p presence) (string, error) {
	if c.KeepPrior && cd.TF != "String" {
		return "", fmt.Errorf("%s: keep_prior is for String children", c.Name)
	}
	if c.EmptyIfAbsent {
		return "", fmt.Errorf("%s: empty_if_absent is for list block children, not object children", c.Name)
	}
	base := schemaFlags(g.body, f.JSONPath, c.Path, p)
	if c.BodyPath != "" {
		base = schemaFlags(g.body, "", c.BodyPath, p)
	}
	base, err := defaultFlags(c, base)
	if err != nil {
		return "", err
	}
	if c.Computed {
		base = optionalComputed
	}
	if c.Required {
		base = requiredFlags
	}
	flags := base
	if d := src.Description; d != "" {
		flags += fmt.Sprintf(", Description: %q", d)
	}
	extra, err := scalarExtra(c, cd.TF, base)
	if err != nil {
		return "", err
	}
	return base + extra + flags[len(base):], nil
}

// objectChild emits one child of an object block into the model, the create and the read code.
// It reports whether the read keeps the value from the prior model.
// objectOut are the builders an object writes into.
type objectOut struct {
	mf, types, schema, to, lits *strings.Builder
	present                     *[]string // read conditions: a pointer response child is set
}

// childKey is the request path of an object child: relative to the object, or BodyPath when it is set.
func childKey(f openapi.Field, c AttributeConfig) string {
	if c.BodyPath != "" {
		return c.BodyPath
	}
	return Join(f.JSONPath, c.Path)
}

// presentCheck adds the read condition of a pointer response child: the object exists when it is set.
func presentCheck(present *[]string, rf openapi.Field, rhs string) {
	if rf.IsPointer {
		*present = append(*present, rhs+" != nil")
	}
}

// keepPriorValue keeps the prior value when the read has none. The API returns some values only once.
func keepPriorValue(c AttributeConfig, val, name, field string) string {
	if !c.KeepPrior {
		return val
	}
	return fmt.Sprintf("tfconv.KeepIfNull(%s, pv%s.%s)", val, name, field)
}

func (g *resolver) objectChild(a AttributeConfig, f openapi.Field, name string, c AttributeConfig, out objectOut) (bool, error) {
	mf, types, schemaAttrs, to, lits, present := out.mf, out.types, out.schema, out.to, out.lits, out.present
	if len(c.Attributes) > 0 {
		return false, fmt.Errorf("%s.%s: nested children are not supported", a.Name, c.Name)
	}
	bkey := childKey(f, c)
	bf, inBody := g.bodyAt(bkey)
	if c.ResponseOnly {
		bf, inBody = openapi.Field{}, false
	}
	rkey := bkey
	if c.ResponsePath != "" {
		rkey = c.ResponsePath
	}
	rf, inResp := g.resp[rkey]
	inResp = inResp && !c.CreateOnly
	if !inBody && !inResp {
		return false, fmt.Errorf("%s: %s not in %s request or %s response", g.res.Name, rkey, g.res.Create, g.res.Read)
	}
	info, err := objectChildSource(a, c, bf, rf, presence{inBody, inResp})
	if err != nil {
		return false, err
	}
	src, cd := info.src, info.cd
	if c.NoComputed {
		return false, fmt.Errorf("%s.%s: no_computed is not supported in object children yet", a.Name, c.Name)
	}
	flags, err := g.objectChildFlags(f, c, src, cd, presence{inBody, inResp})
	if err != nil {
		return false, err
	}
	field := GoName(c.Name)
	objectChildModel(field, c.Name, cd, flags, mf, types, schemaAttrs)
	if inBody {
		if err := g.objectChildTo(bf, field, cd, to); err != nil {
			return false, err
		}
	}
	if !inResp {
		// Request-only: the read does not return it, so keep the value from the prior model.
		if cd.Name == codecStringList {
			// A zero types.List has no element type, so a missing prior model needs a typed null.
			fmt.Fprintf(lits, "%s: tfconv.ListOr(pv%s.%s, types.StringType), ", field, name, field)
		} else {
			fmt.Fprintf(lits, "%s: pv%s.%s, ", field, name, field) // per block: two blocks share From<Read>
		}
		return true, nil
	}
	rhs, err := rvalue(g.resp, rf, g.root)
	if err != nil {
		return false, err
	}
	presentCheck(present, rf, rhs)
	val := keepPriorValue(c, fromCall(cd, bf, rf, presence{inBody, inResp}, rhs), name, field)
	fmt.Fprintf(lits, "%s: %s, ", field, val)
	return c.KeepPrior, nil
}

func (g *resolver) object(a AttributeConfig, f openapi.Field, fields *strings.Builder) error {
	if a.Block != blockList {
		return fmt.Errorf("%s: an object needs block: list", a.Name)
	}
	name := GoName(a.Name)
	elem := GoName(g.res.Name) + name + "Model"
	var mf, types, schemaAttrs, to, lits strings.Builder
	prevNeeded := false
	var present []string
	for _, c := range a.Attributes {
		needed, err := g.objectChild(a, f, name, c, objectOut{&mf, &types, &schemaAttrs, &to, &lits, &present})
		if err != nil {
			return err
		}
		prevNeeded = prevNeeded || needed
	}
	fmt.Fprintf(&g.models, "\ntype %s struct {\n%s}\n\nfunc (%s) AttrTypes() map[string]attr.Type {\n\treturn map[string]attr.Type{%s}\n}\n",
		elem, mf.String(), elem, types.String())
	if to.Len() > 0 {
		lhs := "m." + name
		fmt.Fprintf(&g.to, "\tif e := tfconv.Elements[%s](ctx, %s, diags); len(e) == 1 {\n%s\t}\n", elem, lhs, to.String())
	}
	if lits.Len() > 0 {
		if prevNeeded {
			fmt.Fprintf(&g.from, "\tprev%s := tfconv.Elements[%s](ctx, m.%s, diags)\n\tvar pv%s %s\n\tif len(prev%s) == 1 {\n\t\tpv%s = prev%s[0]\n\t}\n", name, elem, name, name, elem, name, name, name)
		}
		if prevNeeded {
			present = append([]string{fmt.Sprintf("len(prev%s) == 1", name)}, present...)
		}
		list := fmt.Sprintf("tfconv.ListFrom(ctx, %s{}.AttrTypes(), []%s{{%s}}, diags)", elem, elem, lits.String())
		if len(present) == 0 {
			fmt.Fprintf(&g.from, "\tm.%s = %s\n", name, list)
		} else {
			// The object is absent when neither the prior model nor the response has it.
			fmt.Fprintf(&g.from, "\tif %s {\n\t\tm.%s = %s\n\t} else {\n\t\tm.%s = types.ListNull(types.ObjectType{AttrTypes: %s{}.AttrTypes()})\n\t}\n", strings.Join(present, " || "), name, list, name, elem)
		}
	}
	desc := ", Validators: tfconv.MaxOneList()" // two blocks would be dropped silently, so the plan must reject them
	if d := f.Description; d != "" {
		desc += fmt.Sprintf(", Description: %q", d)
	}
	fmt.Fprintf(&g.blocks, "\t\t%q: schema.ListNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{\n%s\t\t}}%s},\n", a.Name, schemaAttrs.String(), desc)
	fmt.Fprintf(fields, "\t%s types.List `tfsdk:%q`\n", name, a.Name)
	return nil
}
