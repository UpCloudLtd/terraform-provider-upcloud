package codegen

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// attrVars are the values of one attribute that its helpers share.
type attrVars struct {
	a           AttributeConfig
	prefix      string
	f, rf, src  openapi.Field
	p           presence
	name        string
	base, flags string // the schema flags before and after the description
	uf          openapi.Field
	inUpd       bool
}

// updField returns the update request field of attribute a. Only top-level attributes take part,
// and no_update leaves an attribute out. An object in the update request is an error, so it is
// never dropped without notice.
func (g *resolver) updField(a AttributeConfig, prefix, key string) (openapi.Field, bool, error) {
	if prefix != "" || a.ResponseOnly || a.NoUpdate {
		return openapi.Field{}, false, nil
	}
	f, ok := g.upd[key]
	if ok && f.Kind == openapi.Object {
		return openapi.Field{}, false, fmt.Errorf("%s: an object is not updated yet, add no_update", a.Name)
	}
	return f, ok, nil
}

// attrFlags returns the schema flags of attribute a. An update-only attribute is Optional and
// Computed. no_computed then drops Computed.
func (g *resolver) attrFlags(a AttributeConfig, prefix string, src openapi.Field, p presence) (string, error) {
	if a.WriteOnly {
		// write_only has no state, so it is never Computed. Its value is null in the plan and the state.
		if a.Required {
			return requiredFlags + ", WriteOnly: true", nil
		}
		return "Optional: true, WriteOnly: true", nil
	}
	flags, err := createDefaultFlags(a, src, schemaFlags(g.body, prefix, a.Path, p))
	if err != nil {
		return "", err
	}
	if _, inUpd, _ := g.updField(a, prefix, Join(prefix, a.Path)); (inUpd || g.res.SetBy[a.Name] != "") && !p.body && prefix == "" {
		flags = optionalComputed // sent on update or by set_by only, so the user can set it
	}
	if flags, err = defaultFlags(a, flags); err != nil {
		return "", err
	}
	if a.Required {
		flags = requiredFlags
	}
	if a.Computed {
		if a.NoComputed {
			return "", fmt.Errorf("%s: computed and no_computed are exclusive", a.Name)
		}
		flags = optionalComputed
	}
	if a.NoComputed {
		if !strings.HasPrefix(flags, optionalFlags) {
			return "", fmt.Errorf("%s: no_computed needs an Optional attribute, not %q", a.Name, flags)
		}
		flags = optionalFlags
	}
	return flags, nil
}

// lookup returns the create body field and the read response field of
// attribute a, and where the attribute is present. response_only drops the
// body field, and create_only drops the response field.
func (g *resolver) lookup(a AttributeConfig, prefix string) (f, rf openapi.Field, p presence) {
	f, p.body = g.bodyAt(Join(prefix, a.Path))
	if a.ResponseOnly {
		f, p.body = openapi.Field{}, false
	}
	rf, p.resp = g.resp[Join(prefix, a.respPath())]
	p.resp = p.resp && !a.CreateOnly
	return f, rf, p
}

// attrs emits one level of attributes. prefix is the JSON path of the list
// element ("" at top level). It returns model fields, AttrTypes entries and
// schema attributes.
func (g *resolver) attrs(as []AttributeConfig, prefix string) (attrParts, error) {
	var fields, types, attrs strings.Builder
	var blocks strings.Builder
	b := attrBuilders{&fields, &types, &attrs, &blocks}
	for _, a := range as {
		if a.ProviderOnly {
			if err := providerOnlyAttr(a, attrBuilders{&fields, &types, &attrs, nil}); err != nil {
				return attrParts{}, err
			}
			continue
		}
		key := Join(prefix, a.Path)
		f, rf, p := g.lookup(a, prefix)
		inBody, inResp := p.body, p.resp
		uf, inUpd, uerr := g.updField(a, prefix, key)
		if uerr != nil {
			return attrParts{}, uerr
		}
		if !inBody && !inResp {
			return attrParts{}, fmt.Errorf("%s: %s not in %s request or %s response", g.res.Name, key, g.res.Create, g.res.Read)
		}
		src := f
		if !inBody {
			src = rf
		}
		v := attrVars{a: a, prefix: prefix, f: f, rf: rf, src: src, p: presence{inBody, inResp}, name: GoName(a.Name), uf: uf, inUpd: inUpd}
		flags, derr := g.attrFlags(a, prefix, src, v.p)
		if derr != nil {
			return attrParts{}, derr
		}
		v.base = flags
		if d := cmp.Or(a.Description, src.Description); d != "" {
			flags += fmt.Sprintf(", Description: %q", d)
		}
		v.flags = flags
		if err := g.attrByKind(v, src.Kind, b); err != nil {
			return attrParts{}, err
		}
	}
	return attrParts{fields: fields.String(), types: types.String(), schema: attrs.String(), blocks: blocks.String()}, nil
}

// attrByKind emits an attribute by its kind: a list, a scalar, or an object.
func (g *resolver) attrByKind(v attrVars, kind string, b attrBuilders) error {
	a, prefix, f, rf := v.a, v.prefix, v.f, v.rf
	if a.Codec == codecTags {
		return g.tagsSet(v, b)
	}
	if v.prefix == "" && strings.Contains(a.Path, "[]") {
		return g.pluckList(v, b)
	}
	switch kind {
	case openapi.Array:
		if a.Codec == codecLabels {
			return g.labelsMap(v, b)
		}
		return g.attrArray(v, b)
	case openapi.Scalar, openapi.Union:
		return g.attrScalar(v, b)
	case openapi.Map:
		return g.stringMap(v, b)
	case openapi.Object:
		if prefix != "" {
			return g.nestedObject(nestedIn{a, prefix, f, rf, v.p}, b)
		}
		return g.attrObject(v, b)
	}
	return fmt.Errorf("%s: kind %s not supported", a.Name, kind)
}

// attrArray emits a list attribute: a nested list inside an element, or a list or set block.
func (g *resolver) attrArray(v attrVars, b attrBuilders) error {
	a, prefix, src, p, name, flags := v.a, v.prefix, v.src, v.p, v.name, v.flags
	if a.Default != nil || a.Sensitive || len(a.PlanModifiers) > 0 || len(a.Validators) > 0 {
		return fmt.Errorf("%s: default, sensitive, plan_modifiers and validators are for scalar attributes", a.Name)
	}
	if prefix == "" && a.Block == "" && len(a.Attributes) == 0 && src.Items == oapiString && (a.Type == typeSet || a.Type == "" && src.UniqueItems) {
		return g.stringSet(v, b)
	}
	if prefix != "" {
		return g.nestedArray(v, b)
	}
	coll, err := arrayColl(a)
	if err != nil {
		return err
	}
	set := coll == setColl
	// A plain block is sent whole when it changed, as a nested list is. A split list is not.
	if v.inUpd && a.split() {
		return fmt.Errorf("%s: a split list is not updated yet, add no_update", a.Name)
	}
	parts, err := g.list(v, coll)
	if err != nil {
		return err
	}
	collName, tfType := typeList, "types.ListType"
	if set {
		collName, tfType = typeSet, "types.SetType"
	}
	fmt.Fprintf(b.fields, "\t%s types.%s `tfsdk:%q`\n", name, collName, a.Name)
	fmt.Fprintf(b.types, "%q: %s{ElemType: types.ObjectType{AttrTypes: %s%sModel{}.AttrTypes()}},", a.Name, tfType, GoName(g.res.Name), name)
	if a.Block == "" {
		if parts.blocks != "" {
			return fmt.Errorf("%s: nested blocks need block: list or set", a.Name)
		}
		if a.Type != "" {
			fmt.Fprintf(b.schema, "\t\t%q: schema.%sAttribute{ElementType: types.ObjectType{AttrTypes: %s%sModel{}.AttrTypes()}, %s},\n", a.Name, a.Type, GoName(g.res.Name), name, flags)
			return nil
		}
		fmt.Fprintf(b.schema, "\t\t%q: schema.ListNestedAttribute{NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{\n%s\t\t}}, %s},\n", a.Name, parts.schema, flags)
		return nil
	}
	desc := ""
	if d := src.Description; d != "" {
		desc = fmt.Sprintf(", Description: %q", d)
	}
	// A block cannot be Required in the framework, so a required block gets a one-element minimum.
	// A split list (action, read_index or read_match) is never required: the other block may give the element.
	// shortcut: a split list whose elements are all required by the API has no validator. Add a check on the combined list when it matters.
	if !a.split() && !a.Optional && schemaFlags(g.body, prefix, a.Path, p) == requiredFlags {
		desc += fmt.Sprintf(", Validators: tfconv.Required%s()", collName)
	}
	blockPart := ""
	if parts.blocks != "" {
		blockPart = ", Blocks: map[string]schema.Block{\n" + parts.blocks + "\t\t}"
	}
	fmt.Fprintf(&g.blocks, "\t\t%q: schema.%sNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{\n%s\t\t}%s}%s},\n", a.Name, collName, parts.schema, blockPart, desc)
	return nil
}

// Type values of a plain list attribute of objects.
const (
	typeList = "List"
	typeSet  = "Set"
)

// arrayColl returns the collection of a top-level list attribute: a set for a set block or type Set.
// type List or Set gives a plain ListAttribute or SetAttribute of objects, not a nested attribute.
func arrayColl(a AttributeConfig) (collection, error) {
	if a.Block != "" && a.Block != blockList && a.Block != blockSet {
		return listColl, fmt.Errorf("%s: block must be list or set, not %q", a.Name, a.Block)
	}
	if a.Type != "" && (a.Block != "" || a.Type != typeList && a.Type != typeSet) {
		return listColl, fmt.Errorf("%s: type on a list must be List or Set, and needs no block", a.Name)
	}
	if a.Block == blockSet || a.Type == typeSet {
		return setColl, nil
	}
	return listColl, nil
}

// split reports whether the list is one of the lists over one API list: action, read_index,
// read_match.
func (a AttributeConfig) split() bool {
	return a.Action != "" || a.ReadIndex != "" || a.ReadMatch != ""
}

// attrScalar emits a scalar or union attribute, and at the top level its request and response conversions.
func (g *resolver) attrScalar(v attrVars, b attrBuilders) error {
	a, prefix, f, rf, p, name := v.a, v.prefix, v.f, v.rf, v.p, v.name
	if a.Codec != "" && prefix == "" {
		return g.codecBlock(v, b)
	}
	inBody, inResp := p.body, p.resp
	c, err := CodecFor(v.src)
	if err != nil {
		return err
	}
	if a.CreateDefault != "" && (prefix != "" || c.TF != tfString || a.CreateDefaultFrom == "") {
		return fmt.Errorf("%s: create_default needs a top-level string with create_default_from", a.Name)
	}
	fmt.Fprintf(b.fields, "\t%s types.%s `tfsdk:%q`\n", name, c.TF, a.Name)
	fmt.Fprintf(b.types, "%q: types.%sType,", a.Name, c.TF)
	extra, err := scalarExtra(a, c.TF, v.base)
	if err != nil {
		return err
	}
	flags := v.base + extra + v.flags[len(v.base):]
	fmt.Fprintf(b.schema, "\t\t%q: schema.%sAttribute{%s},\n", a.Name, c.TF, flags)
	if prefix != "" {
		return nil // list() emits element conversions
	}
	if inBody {
		line, err := bodyLine(a, c, g.body, f, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(&g.to, "\t%s\n", line)
	}
	if v.inUpd && !a.WriteOnly {
		line, err := bodyLine(a, c, g.upd, v.uf, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(&g.updTo, "\tif tfconv.Known(m.%[1]s) && !m.%[1]s.Equal(prior.%[1]s) {\n\t\t%[2]s\n\t}\n", name, line)
	}
	if !inResp {
		return nil
	}
	if a.PreserveUUID {
		if c.Name != "UUID" || prefix != "" {
			return fmt.Errorf("%s: preserve_uuid needs a top-level UUID attribute", a.Name)
		}
		rhs, err := rvalue(g.resp, rf, g.root)
		if err != nil {
			return err
		}
		fmt.Fprintf(&g.from, "\tm.%s = tfconv.UUIDFromPreserving(m.%s, %s)\n", name, name, rhs)
		return nil
	}
	if parents := PointerParents(g.resp, rf, g.root); len(parents) > 0 {
		// A missing parent object gives null, such as properties of a container registry.
		from := fromCall(c, f, rf, presence{inBody, inResp}, g.root+rf.GoPath)
		fmt.Fprintf(&g.from, "\tm.%[1]s = types.%[2]sNull()\n\tif %[3]s {\n\t\tm.%[1]s = %[4]s\n\t}\n", name, c.TF, strings.Join(parents, " && "), from)
	} else {
		rhs, err := rvalue(g.resp, rf, g.root)
		if err != nil {
			return err
		}
		fmt.Fprintf(&g.from, "\tm.%s = %s\n", name, fromCall(c, f, rf, presence{inBody, inResp}, rhs))
	}
	if !a.EmptyIfAbsent {
		return nil
	}
	// The API leaves out a zero value, such as anonymous_pulls_allowed false: read it as "" or false.
	fn := map[string]string{tfString: "EmptyIfNull", tfBool: "FalseIfNull"}[c.TF]
	if fn == "" {
		return fmt.Errorf("%s: empty_if_absent is for String and Bool attributes", a.Name)
	}
	fmt.Fprintf(&g.from, "\tm.%[1]s = tfconv.%[2]s(m.%[1]s)\n", name, fn)
	return nil
}

// nestedArray emits a list inside an element. Only one level of nesting is supported.
func (g *resolver) nestedArray(v attrVars, b attrBuilders) error {
	a, prefix, f, rf, p := v.a, v.prefix, v.f, v.rf, v.p
	if strings.Count(prefix, "[]") != 1 {
		return fmt.Errorf("%s: lists nested deeper than one level are not supported", a.Name)
	}
	return g.nestedList(nestedIn{a, prefix, f, rf, p}, b)
}

// stringSet emits a top-level set of strings, such as the permissions of a registry user. A change
// sends the whole set. The spec gives uniqueItems, or type: Set in the overlay.
func (g *resolver) stringSet(v attrVars, b attrBuilders) error {
	a, name := v.a, v.name
	if v.rf.IsPointer {
		return fmt.Errorf("%s: a set of strings in a response must not be a pointer, add the pointer shape when an API has one", a.Name)
	}
	fmt.Fprintf(b.fields, "\t%s types.Set `tfsdk:%q`\n", name, a.Name)
	fmt.Fprintf(b.types, "%q: types.SetType{ElemType: types.StringType},", a.Name)
	fmt.Fprintf(b.schema, "\t\t%q: schema.SetAttribute{ElementType: types.StringType, %s},\n", a.Name, v.flags)
	if v.p.body {
		fmt.Fprintf(&g.to, "\ttfconv.%s(ctx, &b%s, m.%s, diags)\n", setStringSetFunc(v.f), v.f.GoPath, name)
	}
	if v.inUpd {
		fmt.Fprintf(&g.updTo, "\tif !m.%[1]s.Equal(prior.%[1]s) {\n\t\ttfconv.%[3]s(ctx, &b%[2]s, m.%[1]s, diags)\n\t}\n", name, v.uf.GoPath, setStringSetFunc(v.uf))
	}
	if v.p.resp {
		fmt.Fprintf(&g.from, "\tm.%s = tfconv.StringSetFrom(ctx, %s%s, diags)\n", name, g.root, v.rf.GoPath)
	}
	return nil
}

// setStringSetFunc is the tfconv function that sends a set of strings to a field: a pointer field is optional.
func setStringSetFunc(f openapi.Field) string {
	if f.IsPointer {
		return "SetStringSetPointer"
	}
	return "SetStringSet"
}

// stringMap emits a top-level map of strings, such as the headers of a webhook. A change sends
// the whole map.
func (g *resolver) stringMap(v attrVars, b attrBuilders) error {
	a, name := v.a, v.name
	if v.prefix != "" || v.src.Items != oapiString || a.Codec != "" || a.Default != nil || len(a.PlanModifiers) > 0 || len(a.Validators) > 0 {
		return fmt.Errorf("%s: a map needs a top-level map of strings, without codec, default, plan_modifiers or validators", a.Name)
	}
	for _, f := range []openapi.Field{v.f, v.rf, v.uf} {
		if f.JSONPath != "" && (!f.IsPointer || strings.Contains(f.JSONPath, ".")) {
			return fmt.Errorf("%s: shortcut: a map must be an optional top-level field, add the other shapes when an API has them", a.Name)
		}
	}
	sensitive := ""
	if a.Sensitive {
		sensitive = ", Sensitive: true"
	}
	fmt.Fprintf(b.fields, "\t%s types.Map `tfsdk:%q`\n", name, a.Name)
	fmt.Fprintf(b.types, "%q: types.MapType{ElemType: types.StringType},", a.Name)
	fmt.Fprintf(b.schema, "\t\t%q: schema.MapAttribute{ElementType: types.StringType, %s%s},\n", a.Name, v.flags, sensitive)
	if v.p.body {
		fmt.Fprintf(&g.to, "\ttfconv.SetStringMapPointer(ctx, m.%s, &b%s, diags)\n", name, v.f.GoPath)
	}
	if v.inUpd {
		fmt.Fprintf(&g.updTo, "\tif !m.%[1]s.Equal(prior.%[1]s) {\n\t\ttfconv.SetStringMapPointer(ctx, m.%[1]s, &b%[2]s, diags)\n\t}\n", name, v.uf.GoPath)
	}
	if v.p.resp {
		fmt.Fprintf(&g.from, "\tm.%s = tfconv.StringMapFromPointer(%s%s)\n", name, g.root, v.rf.GoPath)
	}
	return nil
}

// bodyLine returns the statement that sets request field f of fs from the model field name.
func bodyLine(a AttributeConfig, c Codec, fs map[string]openapi.Field, f openapi.Field, name string) (string, error) {
	lhs, optParent, err := LValue(fs, f, "b")
	if err != nil {
		return "", err
	}
	line := SetCall(c.Name, f, lhs, "m."+name)
	if a.CreateDefault != "" {
		fn := a.CreateDefault
		if f.IsPointer {
			fn += ptrSuffix
		}
		line = fmt.Sprintf("tfconv.%s(%s, m.%s, m.%s)", fn, lhs, name, GoName(a.CreateDefaultFrom))
	}
	if optParent {
		// Skip the optional parent object when the value is null, so no empty object is sent.
		line = fmt.Sprintf("if tfconv.Known(m.%s) {\n\t\t%s\n\t}", name, line)
	}
	return line, nil
}

// codecBlock emits a set block of one string. The API sends the string, and tfconv.<Codec> converts it
// to and from the block. The block has the children time and plan, in that order of the string.
func (g *resolver) codecBlock(v attrVars, b attrBuilders) error {
	a, name := v.a, v.name
	if a.Codec != "simple_backup" {
		return fmt.Errorf("%s: unknown codec %q", a.Name, a.Codec)
	}
	if v.prefix != "" || a.Block != blockSet || !v.p.body || !v.p.resp {
		return fmt.Errorf("%s: codec %s needs a top-level set block in the request and the response", a.Name, a.Codec)
	}
	var mf, mtypes, sch strings.Builder
	for _, c := range a.Attributes {
		fmt.Fprintf(&mf, "\t%s types.String `tfsdk:%q`\n", GoName(c.Name), c.Name)
		fmt.Fprintf(&mtypes, "%q: types.StringType,", c.Name)
		fmt.Fprintf(&sch, "\t\t\t%q: schema.StringAttribute{Optional: true},\n", c.Name)
	}
	if got := len(a.Attributes); got != 2 || a.Attributes[0].Name != "time" || a.Attributes[1].Name != "plan" {
		return fmt.Errorf("%s: codec %s needs the children time and plan, in that order", a.Name, a.Codec)
	}
	elem := GoName(g.res.Name) + name + "Model"
	fmt.Fprintf(&g.models, "\ntype %s struct {\n%s}\n\nfunc (%s) AttrTypes() map[string]attr.Type {\n\treturn map[string]attr.Type{%s}\n}\n",
		elem, mf.String(), elem, mtypes.String())
	fmt.Fprintf(b.fields, "\t%s types.Set `tfsdk:%q`\n", name, a.Name)
	fmt.Fprintf(b.types, "%q: types.SetType{ElemType: types.ObjectType{AttrTypes: %s{}.AttrTypes()}},", a.Name, elem)
	fmt.Fprintf(&g.blocks, "\t\t%q: schema.SetNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{\n%s\t\t}}, Validators: tfconv.MaxOneSet()},\n", a.Name, sch.String())
	lhs, _, err := LValue(g.body, v.f, "b")
	if err != nil {
		return err
	}
	fmt.Fprintf(&g.to, "\ttfconv.Set%s%s(ctx, m.%s, %s, diags)\n", codecFunc(a.Codec), suffixOf(v.f), name, lhs)
	rhs, err := rvalue(g.resp, v.rf, g.root)
	if err != nil {
		return err
	}
	if !v.rf.IsPointer && !v.rf.Nullable {
		rhs = "&" + rhs
	}
	fmt.Fprintf(&g.from, "\tm.%s = tfconv.%sFrom%s(%s, %s{}.AttrTypes(), diags)\n", name, codecFunc(a.Codec), suffixOf(v.rf), rhs, elem)
	if v.inUpd {
		ulhs, _, err := LValue(g.upd, v.uf, "b")
		if err != nil {
			return err
		}
		fmt.Fprintf(&g.updTo, "\tif tfconv.Known(m.%[1]s) && !m.%[1]s.Equal(prior.%[1]s) {\n\t\ttfconv.Set%[2]s%[4]s(ctx, m.%[1]s, %[3]s, diags)\n\t}\n", name, codecFunc(a.Codec), ulhs, suffixOf(v.uf))
	}
	return nil
}

// labelsMap emits a list of key and value objects as a Terraform map of strings, converted by tfconv.Labels*.
func (g *resolver) labelsMap(v attrVars, b attrBuilders) error {
	a, name := v.a, v.name
	if a.Codec != codecLabels {
		return fmt.Errorf("%s: unknown codec %q", a.Name, a.Codec)
	}
	if v.prefix != "" || a.Block != "" || len(a.Attributes) > 0 || a.Default != nil || a.Sensitive || len(a.PlanModifiers) > 0 || len(a.Validators) > 0 || !v.p.body || !v.p.resp {
		return fmt.Errorf("%s: codec %s needs a top-level list in the request and the response, without attributes, default, sensitive or plan_modifiers", a.Name, a.Codec)
	}
	fmt.Fprintf(b.fields, "\t%s types.Map `tfsdk:%q`\n", name, a.Name)
	fmt.Fprintf(b.types, "%q: types.MapType{ElemType: types.StringType},", a.Name)
	desc := a.Description
	if desc == "" {
		desc = fmt.Sprintf("User defined key-value pairs to classify the %s.", g.res.Name)
	}
	fmt.Fprintf(b.schema, "\t\t%q: schema.MapAttribute{ElementType: types.StringType, %s, Description: %q, PlanModifiers: tfconv.LabelsPlan(), Validators: %s},\n",
		a.Name, v.base, desc, g.labelsValidators(v.f))
	lhs, _, err := LValue(g.body, v.f, "b")
	if err != nil {
		return err
	}
	fmt.Fprintf(&g.to, "\tif tfconv.Known(m.%[1]s) {\n\t\ttfconv.SetLabels(ctx, m.%[1]s, %[2]s, diags)\n\t}\n", name, lhs)
	rhs := g.root + v.rf.GoPath
	if v.rf.IsPointer {
		rhs = "*" + rhs
	}
	from := "LabelsFrom"
	if g.resp[v.rf.JSONPath+"[].key"].IsPointer {
		from = "LabelsFromPointers"
	}
	fmt.Fprintf(&g.from, "\tm.%s = tfconv.NoLabels()\n", name)
	if checks := PointerChecks(g.resp, v.rf, g.root); len(checks) > 0 {
		fmt.Fprintf(&g.from, "\tif %s {\n\t\tm.%s = tfconv.%s(%s)\n\t}\n", strings.Join(checks, " && "), name, from, rhs)
	} else {
		fmt.Fprintf(&g.from, "\tm.%s = tfconv.%s(%s)\n", name, from, rhs)
	}
	if v.inUpd {
		ulhs, _, err := LValue(g.upd, v.uf, "b")
		if err != nil {
			return err
		}
		fmt.Fprintf(&g.updTo, "\tif tfconv.Known(m.%[1]s) && !m.%[1]s.Equal(prior.%[1]s) {\n\t\ttfconv.SetLabels(ctx, m.%[1]s, %[2]s, diags)\n\t}\n", name, ulhs)
	}
	return nil
}

// labelsValidators returns the label checks: the spec checks of the request field f with derive
// all, else the v5.49.1 checks.
func (g *resolver) labelsValidators(f openapi.Field) string {
	if g.res.Derive != deriveAllValue {
		return "tfconv.LabelsValidators()"
	}
	key, value := g.body[f.JSONPath+"[].key"], g.body[f.JSONPath+"[].value"]
	n := func(v *uint64) uint64 {
		if v == nil {
			return 0
		}
		return *v
	}
	return fmt.Sprintf("tfconv.LabelsValidatorsFor(tfconv.LabelRules{KeyMin: %d, KeyMax: %d, ValueMax: %d, MaxItems: %d})",
		key.MinLength, n(key.MaxLength), n(value.MaxLength), n(f.MaxItems))
}

// tagsSet emits a Terraform set of strings. The read sets it from the response.
// The provider writes it through the tag endpoints because server requests have no tags.
func (g *resolver) tagsSet(v attrVars, b attrBuilders) error {
	a, name := v.a, v.name
	if v.prefix != "" || a.Block != "" || len(a.Attributes) > 0 || a.Default != nil || a.Sensitive || len(a.PlanModifiers) > 0 || len(a.Validators) > 0 || v.p.body || v.inUpd || !v.p.resp {
		return fmt.Errorf("%s: codec %s needs a top-level field in the response only, without attributes, default, sensitive or plan_modifiers", a.Name, a.Codec)
	}
	fmt.Fprintf(b.fields, "\t%s types.Set `tfsdk:%q`\n", name, a.Name)
	fmt.Fprintf(b.types, "%q: types.SetType{ElemType: types.StringType},", a.Name)
	desc := "Tags to attach to the server. Note that tags are an access control feature and only available for a limited set of resources. " +
		"Use labels to describe and filter your resources."
	fmt.Fprintf(b.schema, "\t\t%q: schema.SetAttribute{ElementType: types.StringType, %s, Description: %q, PlanModifiers: tfconv.TagsPlan(), Validators: tfconv.TagsValidators()},\n",
		a.Name, optionalComputed, desc)
	fmt.Fprintf(&g.from, "\tm.%[1]s = tfconv.TagsFrom(r.JSON200%[2]s, m.%[1]s, diags)\n", name, v.rf.GoPath)
	return nil
}

// codecFunc is the conv function name of a codec: simple_backup gives SimpleBackup.
func codecFunc(codec string) string { return GoName(codec) }

// providerOnlyAttr emits an attribute the API does not have, such as address_position. It is a schema
// attribute and a model field. The provider sets it, and a read keeps the prior value.
func providerOnlyAttr(a AttributeConfig, b attrBuilders) error {
	switch a.Type {
	case tfString, tfBool, "Int64":
	default:
		return fmt.Errorf("%s: provider_only needs type String, Bool or Int64, not %q", a.Name, a.Type)
	}
	// The id is read only, so it is Computed and never Optional. Other attributes are Optional and Computed,
	// unless required: true makes them Required.
	flags := optionalComputed
	switch {
	case a.Name == "id":
		flags = "Computed: true"
	case a.Required:
		flags = requiredFlags
	case a.Optional:
		flags = "Optional: true"
	}
	extra, err := scalarExtra(a, a.Type, flags)
	if err != nil {
		return err
	}
	if a.Description != "" {
		extra += fmt.Sprintf(", Description: %q", a.Description)
	}
	fmt.Fprintf(b.fields, "\t%s types.%s `tfsdk:%q`\n", GoName(a.Name), a.Type, a.Name)
	fmt.Fprintf(b.types, "%q: types.%sType,", a.Name, a.Type)
	fmt.Fprintf(b.schema, "\t\t%q: schema.%sAttribute{%s%s},\n", a.Name, a.Type, flags, extra)
	return nil
}

// attrObject emits an object as a one-element block, at the top level only.
func (g *resolver) attrObject(v attrVars, b attrBuilders) error {
	if v.prefix != "" {
		return fmt.Errorf("%s: nested objects are not supported", v.a.Name)
	}
	return g.object(v.a, v.src, b.fields)
}

// pluckList emits a Computed list of one scalar of each element of a response list, such as
// the UUIDs of router.attached_networks.network[].uuid. The list is sorted, so the API order
// gives no diff. No element gives an empty list.
func (g *resolver) pluckList(v attrVars, b attrBuilders) error {
	a, rf, name := v.a, v.rf, v.name
	listPath, _, _ := strings.Cut(a.Path, "[]")
	lf, ok := g.resp[listPath]
	if !ok || v.p.body || rf.Kind != openapi.Scalar || len(a.PlanModifiers) > 0 || a.Codec != "" || a.Default != nil {
		return fmt.Errorf("%s: a list of an element scalar must be a plain response scalar", a.Name)
	}
	c, err := CodecFor(rf)
	if err != nil {
		return err
	}
	elemType := "types." + c.TF + "Type"
	src := g.root + lf.GoPath
	if lf.IsPointer {
		src = "*" + src
	}
	leaf := fromCall(c, rf, rf, presence{resp: true}, "v"+strings.TrimPrefix(rf.GoPath, lf.GoPath+"[i]"))
	fmt.Fprintf(b.fields, "\t%s types.List `tfsdk:%q`\n", name, a.Name)
	fmt.Fprintf(b.types, "%q: types.ListType{ElemType: %s},", a.Name, elemType)
	fmt.Fprintf(b.schema, "\t\t%q: schema.ListAttribute{ElementType: %s, Computed: true},\n", a.Name, elemType)
	fmt.Fprintf(&g.from, "\tvar %s []attr.Value\n", Lower(name))
	guard := strings.Join(PointerChecks(g.resp, lf, g.root), " && ")
	if guard != "" {
		fmt.Fprintf(&g.from, "\tif %s {\n", guard)
	}
	fmt.Fprintf(&g.from, "\tfor _, v := range %s {\n\t\t%s = append(%[2]s, %s)\n\t}\n", src, Lower(name), leaf)
	if guard != "" {
		g.from.WriteString("\t}\n")
	}
	fmt.Fprintf(&g.from, "\tm.%s = tfconv.SortedList(%s, %s, diags)\n", name, elemType, Lower(name))
	return nil
}
