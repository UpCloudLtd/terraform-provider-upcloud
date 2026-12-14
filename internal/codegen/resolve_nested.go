package codegen

import (
	"fmt"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// nestedList emits a list inside a list element, one level deep: the element is
// the list element at prefix, and a is the nested list. Its create code loops inside the
// parent's to loop, its read code loops inside the parent's from loop. Only scalar children.
// shortcut: a nested list is request and response, with no options and no nested block.
func (g *resolver) nestedList(in nestedIn, out attrBuilders) error {
	a, prefix, f, rf := in.a, in.prefix, in.f, in.rf
	inBody, inResp := in.p.body, in.p.resp
	fields, types, schemaAttrs := out.fields, out.types, out.schema
	if !inBody || !inResp {
		return fmt.Errorf("%s: a nested list must be in both the request and the response", a.Name)
	}
	if a.Block != "" && a.Block != blockSet && a.Block != blockList {
		return fmt.Errorf("%s: block must be list or set, not %q", a.Name, a.Block)
	}
	if a.CreateOnly || a.ResponsePath != "" || a.Action != "" || (a.ReadIndex != "" && a.ReadIndex != readTail) || a.ReadMatch != "" || a.Default != nil || a.Sensitive || a.NoComputed || len(a.Validators) > 0 {
		return fmt.Errorf("%s: options are not supported on a nested list", a.Name)
	}
	name := GoName(a.Name)
	elem := GoName(g.res.Name) + GoName(g.element.name) + name + "Model"
	nestedPath := Join(prefix, a.Path) + "[]"
	parts, err := g.attrs(a.Attributes, nestedPath)
	if err != nil {
		return err
	}
	childFields, childTypes, childSchema := parts.fields, parts.types, parts.schema
	childSchema = strings.ReplaceAll(childSchema, "\t\t\"", "\t\t\t\"")
	if parts.blocks != "" {
		return fmt.Errorf("%s: blocks inside a nested list are not supported", a.Name)
	}
	fmt.Fprintf(&g.models, "\ntype %s struct {\n%s}\n\nfunc (%s) AttrTypes() map[string]attr.Type {\n\treturn map[string]attr.Type{%s}\n}\n",
		elem, childFields, elem, childTypes)
	coll, tfType := typeList, "types.ListType"
	if a.Block == blockSet {
		coll, tfType = typeSet, "types.SetType"
	}
	if a.Block != "" {
		fmt.Fprintf(out.blocks, "\t\t\t%q: schema.%sNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{\n%s\t\t\t}}},\n", a.Name, coll, childSchema)
	} else {
		flags := schemaFlags(g.body, prefix, a.Path, presence{inBody, inResp})
		if d := f.Description; d != "" {
			flags += fmt.Sprintf(", Description: %q", d)
		}
		fmt.Fprintf(schemaAttrs, "\t\t%q: schema.ListNestedAttribute{NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{\n%s\t\t}}, %s},\n", a.Name, childSchema, flags)
	}
	fmt.Fprintf(fields, "\t%s types.%s `tfsdk:%q`\n", name, coll, a.Name)
	fmt.Fprintf(types, "%q: %s{ElemType: types.ObjectType{AttrTypes: %s{}.AttrTypes()}},", a.Name, tfType, elem)

	if err := g.nestedCreate(a, prefix, nestedPath, name, elem, f); err != nil {
		return err
	}
	return g.nestedRead(a, prefix, nestedPath, name, elem, rf)
}

// nestedObject emits an object inside a list element as a one-element list block, e.g. backup_rule.
// The request sends it when the element has the block. The read keeps it when the response has it.
func (g *resolver) nestedObject(in nestedIn, out attrBuilders) error {
	a, prefix, f := in.a, in.prefix, in.f
	if !in.p.body || (!in.p.resp && !a.CreateOnly) {
		return fmt.Errorf("%s: a nested object must be in the request, and in the response unless create_only", a.Name)
	}
	if a.Block != blockList || a.ResponsePath != "" || a.Action != "" || a.ReadIndex != "" || a.ReadMatch != "" || a.Default != nil || a.Sensitive || a.NoComputed || len(a.Validators) > 0 {
		return fmt.Errorf("%s: a nested object needs block: list and no other options", a.Name)
	}
	name := GoName(a.Name)
	elem := GoName(g.res.Name) + GoName(g.element.name) + name + "Model"
	objPath := Join(prefix, a.Path)
	parts, err := g.attrs(a.Attributes, objPath)
	if err != nil {
		return err
	}
	if parts.blocks != "" {
		return fmt.Errorf("%s: blocks inside a nested object are not supported", a.Name)
	}
	childSchema := strings.ReplaceAll(parts.schema, "\t\t\"", "\t\t\t\"")
	fmt.Fprintf(&g.models, "\ntype %s struct {\n%s}\n\nfunc (%s) AttrTypes() map[string]attr.Type {\n\treturn map[string]attr.Type{%s}\n}\n",
		elem, parts.fields, elem, parts.types)
	fmt.Fprintf(out.blocks, "\t\t\t%q: schema.ListNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{\n%s\t\t\t}}, Validators: tfconv.MaxOneList()},\n", a.Name, childSchema)
	fmt.Fprintf(out.fields, "\t%s types.List `tfsdk:%q`\n", name, a.Name)
	fmt.Fprintf(out.types, "%q: types.ListType{ElemType: types.ObjectType{AttrTypes: %s{}.AttrTypes()}},", a.Name, elem)
	if err := g.objectCreate(a, prefix, objPath, name, elem, f); err != nil {
		return err
	}
	if a.CreateOnly {
		// The API does not return the object, so the element keeps the prior value, as create_only children do.
		fmt.Fprintf(&g.element.literal, "%s: tfconv.ListOr(pv.%s, types.ObjectType{AttrTypes: %s{}.AttrTypes()}), ", name, name, elem)
		return nil
	}
	orf, ok := g.resp[Join(prefix, a.respPath())]
	if !ok {
		return fmt.Errorf("%s: not in the response", a.Name)
	}
	// rf is the field of the object itself here, so the list field comes from the prefix.
	listRF, ok := g.resp[strings.TrimSuffix(prefix, "[]")]
	if !ok {
		return fmt.Errorf("%s: the list of the element is not in the response", a.Name)
	}
	return g.objectRead(a, prefix, objPath, name, elem, listRF, orf)
}

// objectCreate sets the nested object of a list element when the element has one.
func (g *resolver) objectCreate(a AttributeConfig, prefix, objPath, name, elem string, bf openapi.Field) error {
	ix := g.element.index
	base, err := RelativeWriteTarget(g.body, prefix, bf, "dst["+ix+"]")
	if err != nil {
		return err
	}
	expr := strings.TrimPrefix(base, "&") // the object itself, or tfconv.Alloc of it for a pointer
	var inner strings.Builder
	for _, c := range a.Attributes {
		cf, ok := g.bodyAt(Join(objPath, c.Path))
		if !ok || c.ResponseOnly {
			continue
		}
		cd, err := CodecFor(cf)
		if err != nil {
			return err
		}
		fmt.Fprintf(&inner, "\t\t\t\t%s\n", SetCall(cd.Name, cf, "&"+expr+cf.GoPath[strings.LastIndex(cf.GoPath, "."):], "e"+name+"[0]."+GoName(c.Name)))
	}
	if inner.Len() > 0 {
		fmt.Fprintf(&g.element.to, "\t\t\tif e%[1]s := tfconv.Elements[%[2]s](ctx, e[%[3]s].%[1]s, diags); len(e%[1]s) == 1 {\n%[4]s\t\t\t}\n", name, elem, ix, inner.String())
	}
	return nil
}

// objectRead reads the nested object of a list element into the one-element list the element holds.
func (g *resolver) objectRead(a AttributeConfig, prefix, objPath, name, elem string, listRF, orf openapi.Field) error {
	src := "v" + strings.TrimPrefix(orf.GoPath, listRF.GoPath+"["+g.element.index+"]")
	var lits strings.Builder
	for _, c := range a.Attributes {
		crf, ok := g.resp[Join(objPath, c.respPath())]
		if !ok {
			continue
		}
		cf, inB := g.bodyAt(Join(objPath, c.Path))
		srcF := crf
		if inB {
			srcF = cf
		}
		cd, err := CodecFor(srcF)
		if err != nil {
			return err
		}
		fmt.Fprintf(&lits, "%s: %s, ", GoName(c.Name), fromCall(cd, cf, crf, presence{inB, true}, "w"+crf.GoPath[strings.LastIndex(crf.GoPath, "."):]))
	}
	fmt.Fprintf(&g.element.from, "\t\tvar nested%s []%s\n", name, elem)
	if orf.IsPointer {
		fmt.Fprintf(&g.element.from, "\t\tif %s != nil {\n", src)
	}
	fmt.Fprintf(&g.element.from, "\t\t\tw := %s\n\t\t\tnested%s = append(nested%[2]s, %s{%s})\n", src, name, elem, lits.String())
	if orf.IsPointer {
		g.element.from.WriteString("\t\t}\n")
	}
	fmt.Fprintf(&g.element.literal, "%s: tfconv.ListFrom(ctx, %s{}.AttrTypes(), nested%s, diags), ", name, elem, name)
	return nil
}

// nestedCreate emits the create loop of a nested list inside the parent's to loop.
func (g *resolver) nestedCreate(a AttributeConfig, prefix, nestedPath, name, elem string, f openapi.Field) error {
	ix := g.element.index
	elemsFn := "Elements"
	if a.Block == blockSet {
		elemsFn = "SetElements"
	}
	dst, err := RelativeWriteTarget(g.body, prefix, f, "dst["+ix+"]")
	if err != nil {
		return err
	}
	for _, c := range a.Attributes {
		if strings.Contains(c.Path, ".") || c.Block != "" || c.Action != "" || c.ReadIndex != "" || c.ResponsePath != "" || c.ResponseOnly || c.ReadMatch != "" {
			return fmt.Errorf("%s.%s: only plain scalar children are supported in a nested list", a.Name, c.Name)
		}
	}
	var inner strings.Builder
	for _, c := range a.Attributes {
		cf, ok := g.bodyAt(Join(nestedPath, c.Path))
		if !ok {
			continue
		}
		if cf.Kind == openapi.Array {
			return fmt.Errorf("%s.%s: only scalar children of a nested list are supported", a.Name, c.Name)
		}
		cd, err := CodecFor(cf)
		if err != nil {
			return err
		}
		fmt.Fprintf(&inner, "\t\t\t\t\t%s\n", SetCall(cd.Name, cf, "&dst"+name+"[j]"+cf.GoPath[strings.LastIndex(cf.GoPath, "."):], "e"+name+"[j]."+GoName(c.Name)))
	}
	if inner.Len() > 0 { // a list with only response children has nothing to send
		fmt.Fprintf(&g.element.to, "\t\t\tif e%[1]s := tfconv.%[6]s[%[2]s](ctx, e[%[3]s].%[1]s, diags); len(e%[1]s) > 0 {\n\t\t\t\tdst%[1]s := tfconv.Grow(%[4]s, len(e%[1]s))\n\t\t\t\tfor j := range e%[1]s {\n%[5]s\t\t\t\t}\n\t\t\t}\n",
			name, elem, ix, dst, inner.String(), elemsFn)
	}

	return nil
}

// nestedRead emits the read loop of a nested list inside the parent's from loop.
func (g *resolver) nestedRead(a AttributeConfig, prefix, nestedPath, name, elem string, rf openapi.Field) error {
	src, guards, err := relRead(g.resp, prefix, rf, "v")
	if err != nil {
		return err
	}
	var lits strings.Builder
	for _, c := range a.Attributes {
		crf, ok := g.resp[Join(nestedPath, c.Path)]
		if !ok || c.CreateOnly {
			return fmt.Errorf("%s.%s: a nested child must be in the response", a.Name, c.Name)
		}
		cf, inB := g.bodyAt(Join(nestedPath, c.Path))
		if inB && cf.Kind == openapi.Array {
			return fmt.Errorf("%s.%s: lists in nested lists are not supported", a.Name, c.Name)
		}
		src := crf
		if inB {
			src = cf
		}
		cd, err := CodecFor(src)
		if err != nil {
			return err
		}
		fmt.Fprintf(&lits, "%s: %s, ", GoName(c.Name), fromCall(cd, cf, crf, presence{inB, true}, "w"+crf.GoPath[strings.LastIndex(crf.GoPath, "."):]))
	}
	fmt.Fprintf(&g.element.from, "\t\tvar nested%s []%s\n", name, elem)
	if len(guards) > 0 {
		fmt.Fprintf(&g.element.from, "\t\tif %s {\n", strings.Join(guards, " && "))
	}
	if a.ReadIndex == readTail {
		src = "tfconv.Tail(" + src + ")" // the first entry is the primary address, read as a field of the element
	}
	fmt.Fprintf(&g.element.from, "\t\tfor _, w := range %s {\n\t\t\tnested%s = append(nested%[2]s, %s{%s})\n\t\t}\n", src, name, elem, lits.String())
	if len(guards) > 0 {
		g.element.from.WriteString("\t\t}\n")
	}
	fromFn := "ListFrom"
	if a.Block == blockSet {
		fromFn = "SetFrom"
	}
	fmt.Fprintf(&g.element.literal, "%s: tfconv.%s(ctx, %s{}.AttrTypes(), nested%s, diags), ", name, fromFn, elem, name)
	return nil
}
