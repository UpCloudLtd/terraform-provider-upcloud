package codegen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// list emits a list of objects: the element model, the request loop and the
// read loop. It returns the schema attributes of the element.
// respPath is the response field of a: ResponsePath, or Path when they match.
func (a AttributeConfig) respPath() string {
	if a.ResponsePath != "" {
		return a.ResponsePath
	}
	return a.Path
}

// set picks a set instead of a list: tfconv.SetElements and tfconv.SetFrom.
func (g *resolver) list(v attrVars, coll collection) (attrParts, error) {
	a, f, rf, p := v.a, v.f, v.rf, v.p
	if len(a.Attributes) == 0 {
		// The element loops would convert nothing, and the Go would not compile.
		return attrParts{}, fmt.Errorf("%s: a list of objects needs child attributes: map a child with parent: %s, or set a codec", a.Name, a.Name)
	}
	a.Attributes = firstOfAttrs(a.Attributes)
	set := coll == setColl
	ix := "i" // element index in the generated loops; a nested list uses the next letter
	elemsFn, fromFn := "Elements", "ListFrom"
	if set {
		elemsFn, fromFn = "SetElements", "SetFrom"
	}
	name := GoName(a.Name)
	elem := GoName(g.res.Name) + name + "Model" // resource prefix: files share one package
	variant, _, err := branchOf(g.body, a)
	if err != nil {
		return attrParts{}, err
	}
	if variant == "" {
		variant = g.variant
	}
	child := &resolver{res: g.res, body: g.body, resp: g.resp, upd: g.upd, root: g.root, variant: variant, element: &elementContext{name: name, index: ix}}
	parts, err := child.attrs(a.Attributes, a.Path+"[]")
	if err != nil {
		return attrParts{}, err
	}
	g.models.WriteString(child.models.String())
	fields, attrTypes, nested := parts.fields, parts.types, parts.schema
	nestedTo, nestedFrom, nestedLit := child.element.to.String(), child.element.from.String(), child.element.literal.String()
	for _, c := range a.Attributes {
		if strings.Contains(c.Path, ".") && c.FirstOf == "" && g.bodyField(Join(a.Path+"[]", c.Path)).Kind != openapi.Array {
			// &dst[i].a.b compiles even when a is a pointer, then panics on nil.
			return attrParts{}, fmt.Errorf("%s.%s: nested paths in list elements are not supported", a.Name, c.Name)
		}
	}
	nested = strings.ReplaceAll(nested, "\t\t\"", "\t\t\t\"")
	fmt.Fprintf(&g.models, "\ntype %s struct {\n%s}\n\nfunc (%s) AttrTypes() map[string]attr.Type {\n\treturn map[string]attr.Type{%s}\n}\n",
		elem, fields, elem, attrTypes)
	lc := listCtx{a: a, f: f, rf: rf, p: p, name: name, elem: elem, ix: ix, elemsFn: elemsFn, fromFn: fromFn, update: v.uf, inUpdate: v.inUpd, variant: variant}
	actionPath, err := g.listCheck(lc)
	if err != nil {
		return attrParts{}, err
	}
	if err := g.listTo(lc, actionPath, nestedTo); err != nil {
		return attrParts{}, err
	}
	if p.resp {
		if err := g.listFrom(lc, nestedFrom, nestedLit); err != nil {
			return attrParts{}, err
		}
	}
	return attrParts{schema: nested, blocks: parts.blocks}, nil
}

// listCtx is what the list helpers share: the list attribute and its generated names.
type listCtx struct {
	a               AttributeConfig
	f, rf           openapi.Field
	p               presence
	name, elem, ix  string
	elemsFn, fromFn string
	update          openapi.Field
	inUpdate        bool
	variant         string // oneOf branch of the element, or ""
}

// listCheck validates the read and create options of a list and returns the paths they need.
func (g *resolver) listCheck(lc listCtx) (actionPath string, err error) {
	a, f, ix := lc.a, lc.f, lc.ix
	for _, c := range a.Attributes {
		if c.Codec != codecStorageAddress {
			continue
		}
		pos, ok := childNamed(a, c.Position)
		if !ok || !pos.ProviderOnly || c.Position == "" {
			return "", fmt.Errorf("%s.%s: storage_address needs a provider_only sibling named by position", a.Name, c.Name)
		}
		if _, inBody := lookup(g.body, Join(a.Path+"[]", c.Path), lc.variant); !inBody {
			return "", fmt.Errorf("%s.%s: storage_address needs a request field", a.Name, c.Name)
		}
		if _, inResp := g.resp[Join(a.Path+"[]", c.respPath())]; !inResp {
			return "", fmt.Errorf("%s.%s: storage_address needs a response field", a.Name, c.Name)
		}
	}
	inBody, inResp := lc.p.body, lc.p.resp
	if a.Action != "" && !inBody {
		return "", fmt.Errorf("%s: action needs a request field", a.Name)
	}
	if a.ReadIndex != "" && !inResp {
		return "", fmt.Errorf("%s: read_index needs a response field", a.Name)
	}
	if a.ReadIndex != "" && a.ReadIndex != "first" && a.ReadIndex != readTail {
		return "", fmt.Errorf("%s: read_index must be first or rest, not %q", a.Name, a.ReadIndex)
	}
	if a.Action != "" {
		// Each oneOf branch of the element needs its own non-pointer action field.
		actionKey := Join(a.Path+"[]", "action")
		variants := variantsUnder(g.body, a.Path+"[]")
		if len(variants) == 0 {
			variants = []string{""}
		}
		var af openapi.Field
		for _, v := range variants {
			f, ok := g.body[variantKey(actionKey, v)]
			if !ok || f.IsPointer {
				return "", fmt.Errorf("%s: action needs a non-pointer action field in the request", a.Name)
			}
			af = f
		}
		actionPath = strings.TrimPrefix(af.GoPath, f.GoPath+"["+ix+"]")
	}

	return actionPath, nil
}

// listTo emits the list conversion of the create request and, when the update request sets the
// list, of the update request. The update converts the list only when it changed.
func (g *resolver) listTo(lc listCtx, actionPath, nestedTo string) error {
	if lc.p.body {
		loop, err := listLoop(lc, g.body, lc.f, actionPath, nestedTo)
		if err != nil {
			return err
		}
		g.to.WriteString(loop)
	}
	if !lc.inUpdate {
		return nil
	}
	if nestedTo != "" {
		return fmt.Errorf("%s: a nested list is not updated yet, add no_update", lc.a.Name)
	}
	for _, c := range lc.a.Attributes {
		if _, ok := g.upd[Join(lc.a.Path+"[]", c.Path)]; !ok && !c.ResponseOnly && !c.ProviderOnly {
			return fmt.Errorf("%s.%s: not in the update request, add no_update", lc.a.Name, c.Name)
		}
	}
	loop, err := listLoop(lc, g.upd, lc.update, "", "")
	if err != nil {
		return err
	}
	fmt.Fprintf(&g.updTo, "\tif tfconv.Known(m.%[1]s) && !m.%[1]s.Equal(prior.%[1]s) {\n%[2]s\t}\n", lc.name, loop)
	return nil
}

// firstOfAttributes returns the children with their paths inside the first element of the nested list
// they name: ip_addresses.ip_address[].address for first_of ip_addresses.ip_address and path address.
func firstOfAttrs(as []AttributeConfig) []AttributeConfig {
	out := make([]AttributeConfig, len(as))
	copy(out, as)
	for i, c := range out {
		if c.FirstOf == "" {
			continue
		}
		out[i].Path = c.FirstOf + "[]." + c.Path
		if c.ResponsePath != "" {
			out[i].ResponsePath = c.FirstOf + "[]." + c.ResponsePath
		}
	}
	return out
}

// childNamed returns the child of a list element with the name.
func childNamed(a AttributeConfig, name string) (AttributeConfig, bool) {
	for _, c := range a.Attributes {
		if c.Name == name {
			return c, true
		}
	}
	return AttributeConfig{}, false
}

// ownerOfPosition returns the storage_address child whose position is the named child.
func ownerOfPosition(a AttributeConfig, name string) (AttributeConfig, bool) {
	for _, c := range a.Attributes {
		if c.Codec == codecStorageAddress && c.Position == name {
			return c, true
		}
	}
	return AttributeConfig{}, false
}

// derivedPosition reports whether the named child is read from the response address, not kept.
func derivedPosition(a AttributeConfig, name string) bool {
	_, ok := ownerOfPosition(a, name)
	return ok
}

// addressArg is the response address field as an argument: a pointer, or the address of a value.
func addressArg(crf, rf openapi.Field, ix string) string {
	expr := "v" + strings.TrimPrefix(crf.GoPath, rf.GoPath+"["+ix+"]")
	if crf.IsPointer {
		return expr
	}
	return "&" + expr
}

// foVar is the Go variable that holds a first_of child while a read builds an element.
func foVar(c AttributeConfig) string { return "fo" + GoName(c.Name) }

// firstOfWrites writes the first element of each nested list that a child names, for each list element.
// The element is added with tfconv.Grow, so each interface gets one entry.
func firstOfWrites(a AttributeConfig, fs map[string]openapi.Field, ff openapi.Field, ix string) (string, error) {
	var sb strings.Builder
	seen := map[string]bool{}
	for _, c := range a.Attributes {
		if c.FirstOf == "" || seen[c.FirstOf] {
			continue
		}
		seen[c.FirstOf] = true
		hasBody := false
		for _, cc := range a.Attributes {
			_, inBody := fs[Join(a.Path+"[]", cc.Path)]
			hasBody = hasBody || (cc.FirstOf == c.FirstOf && inBody && !cc.ResponseOnly)
		}
		if !hasBody {
			continue // response-only group: nothing to send
		}
		var body strings.Builder
		lf, ok := fs[Join(a.Path+"[]", c.FirstOf)]
		if !ok {
			return "", fmt.Errorf("%s: first_of %s is not a list in the request", a.Name, c.FirstOf)
		}
		nested := strings.TrimSuffix(strings.TrimPrefix(lf.GoPath, ff.GoPath+"["+ix+"]"), "["+ix+"]")
		for _, cc := range a.Attributes {
			cf, inBody := fs[Join(a.Path+"[]", cc.Path)]
			if cc.FirstOf != c.FirstOf || !inBody || cc.ResponseOnly {
				continue
			}
			cd, _ := CodecFor(cf)
			fmt.Fprintf(&body, "\t\t\t\t%s\n", SetCall(cd.Name, cf, "&fo[0]"+strings.TrimPrefix(cf.GoPath, lf.GoPath+"["+ix+"]"), "e["+ix+"]."+GoName(cc.Name)))
		}
		fmt.Fprintf(&sb, "\t\t\t{\n\t\t\t\tfo := tfconv.Grow(&dst[%s]%s, 1)\n%s\t\t\t}\n", ix, nested, body.String())
	}
	return sb.String(), nil
}

// firstOfReads declares the first_of children and reads them from the first element of their nested
// list in the response. A child the response lacks stays null.
func (g *resolver) firstOfReads(a AttributeConfig, rf openapi.Field, ix string) (string, error) {
	var sb strings.Builder
	seen := map[string]bool{}
	for _, c := range a.Attributes {
		if c.FirstOf == "" || seen[c.FirstOf] {
			continue
		}
		seen[c.FirstOf] = true
		lf, ok := g.resp[Join(a.Path+"[]", c.FirstOf)]
		if !ok {
			return "", fmt.Errorf("%s: first_of %s is not a list in the response", a.Name, c.FirstOf)
		}
		nested := strings.TrimSuffix(strings.TrimPrefix(lf.GoPath, rf.GoPath+"["+ix+"]"), "["+ix+"]")
		guard := fmt.Sprintf("len(v%s) > 0", nested)
		if i := strings.LastIndex(c.FirstOf, "."); i >= 0 {
			if pf, ok := g.resp[Join(a.Path+"[]", c.FirstOf[:i])]; ok && pf.IsPointer {
				guard = fmt.Sprintf("v%s != nil && %s", strings.TrimPrefix(pf.GoPath, rf.GoPath+"["+ix+"]"), guard)
			}
		}
		var decls, sets strings.Builder
		for _, cc := range a.Attributes {
			crf, ok := g.resp[Join(a.Path+"[]", cc.respPath())]
			if cc.FirstOf != c.FirstOf || !ok {
				continue
			}
			cf, inBody := g.bodyAt(Join(a.Path+"[]", cc.Path))
			if cc.ResponseOnly {
				cf, inBody = openapi.Field{}, false
			}
			src := crf
			if inBody {
				src = cf
			}
			cd, _ := CodecFor(src)
			fmt.Fprintf(&decls, "\t\tvar %s types.%s\n", foVar(cc), cd.TF)
			fmt.Fprintf(&sets, "\t\t\t%s = %s\n", foVar(cc), fromCall(cd, cf, crf, presence{inBody, true}, "fo"+strings.TrimPrefix(crf.GoPath, lf.GoPath+"["+ix+"]")))
		}
		if decls.Len() == 0 {
			continue
		}
		sb.WriteString(decls.String())
		fmt.Fprintf(&sb, "\t\tif %s {\n\t\t\tfo := v%s[0]\n%s\t\t}\n", guard, nested, sets.String())
	}
	return sb.String(), nil
}

// branchOf returns the oneOf branch that a list element takes for the action of the list, with its
// Go type. Both are empty when the element has no branch.
func branchOf(fs map[string]openapi.Field, a AttributeConfig) (variant, typ string, err error) {
	variants := variantsUnder(fs, a.Path+"[]")
	if len(variants) == 0 || a.Action == "" {
		return "", "", nil
	}
	for _, v := range variants {
		for _, f := range fs {
			if f.Variant == v && f.VariantAction == a.Action {
				return v, f.VariantType, nil
			}
		}
	}
	return "", "", fmt.Errorf("%s: no oneOf branch has action %q", a.Name, a.Action)
}

// elemSets returns the set calls that copy the scalar attributes of list element ix. A branch
// attribute writes through br, the branch value of the element.
func elemSets(a AttributeConfig, fs map[string]openapi.Field, ff openapi.Field, variant, ix string) string {
	var sb strings.Builder
	for _, c := range a.Attributes {
		cf, ok := lookup(fs, Join(a.Path+"[]", c.Path), variant)
		if !ok || cf.Kind == openapi.Array || cf.Kind == openapi.Object || c.ResponseOnly || c.FirstOf != "" || c.Codec == codecStorageAddress {
			continue
		}
		cd, _ := CodecFor(cf)
		dstExpr := "&dst[" + ix + "]" + strings.TrimPrefix(cf.GoPath, ff.GoPath+"["+ix+"]")
		if cf.Variant != "" {
			dstExpr = "&br" + strings.TrimPrefix(cf.GoPath, ff.GoPath+"["+ix+"]")
		}
		fmt.Fprintf(&sb, "\t\t\t%s\n", SetCall(cd.Name, cf, dstExpr, "e["+ix+"]."+GoName(c.Name)))
	}
	return sb.String()
}

// listLoop returns the loop that converts the elements of the list into list field ff of fs.
// A list whose elements are a oneOf union writes each element through its branch, br.
func listLoop(lc listCtx, fs map[string]openapi.Field, ff openapi.Field, actionPath, nestedTo string) (string, error) {
	a, ix, name, elem, elemsFn := lc.a, lc.ix, lc.name, lc.elem, lc.elemsFn
	dst, _, err := LValue(fs, ff, "b")
	if err != nil {
		return "", err
	}
	variant, typ, err := branchOf(fs, a)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "\tif e := tfconv.%s[%s](ctx, m.%s, diags); e != nil {\n\t\tdst := tfconv.Grow(%s, len(e))\n\t\tfor %s := range e {\n", elemsFn, elem, name, dst, ix)
	target := "dst[" + ix + "]"
	if typ != "" {
		fmt.Fprintf(&sb, "\t\t\tvar br upcloud.%s\n", typ)
		target = "br"
	}
	sb.WriteString(elemSets(a, fs, ff, variant, ix))
	for _, c := range a.Attributes {
		if c.Codec != codecStorageAddress {
			continue
		}
		cf := fs[Join(a.Path+"[]", c.Path)]
		fn := "SetStorageAddress"
		if cf.IsPointer {
			fn += "Pointer"
		}
		fmt.Fprintf(&sb, "\t\t\ttfconv.%s(&dst[%s]%s, e[%s].%s, e[%s].%s)\n", fn, ix, strings.TrimPrefix(cf.GoPath, ff.GoPath+"["+ix+"]"), ix, GoName(c.Name), ix, GoName(c.Position))
	}
	fw, err := firstOfWrites(a, fs, ff, ix)
	if err != nil {
		return "", err
	}
	sb.WriteString(fw)
	if a.Action != "" {
		fmt.Fprintf(&sb, "\t\t\t%s%s = %q\n", target, actionPath, a.Action)
	}
	if typ != "" {
		fmt.Fprintf(&sb, "\t\t\tif err := dst[%s].From%s(br); err != nil {\n\t\t\t\tdiags.AddError(%q, err.Error())\n\t\t\t}\n", ix, typ, a.Name)
	}
	sb.WriteString(nestedTo)
	sb.WriteString("\t\t}\n\t}\n")
	return sb.String(), nil
}

// listLiteral returns the fields of one element literal, the read of each child in the response.
func (g *resolver) listLiteral(a AttributeConfig, rf openapi.Field, ix, name, variant string) string {
	var lit strings.Builder
	for _, c := range a.Attributes {
		if c.FirstOf != "" {
			fmt.Fprintf(&lit, "%s: %s, ", GoName(c.Name), foVar(c))
			continue
		}
		if c.Codec == codecStorageAddress {
			if crf, ok := g.resp[Join(a.Path+"[]", c.respPath())]; ok {
				fmt.Fprintf(&lit, "%s: tfconv.StorageBus(%s), ", GoName(c.Name), addressArg(crf, rf, ix))
			}
			continue
		}
		if c.ProviderOnly {
			if owner, ok := ownerOfPosition(a, c.Name); ok {
				crf := g.resp[Join(a.Path+"[]", owner.respPath())]
				fmt.Fprintf(&lit, "%s: tfconv.StoragePosition(%s), ", GoName(c.Name), addressArg(crf, rf, ix))
				continue
			}
		}
		if k := lookupField(g.body, Join(a.Path+"[]", c.Path), variant).Kind; k == openapi.Array || k == openapi.Object {
			continue // a nested list is in nestedLit
		}
		if _, inBody := lookup(g.body, Join(a.Path+"[]", c.Path), variant); (c.ProviderOnly && !derivedPosition(a, c.Name)) || (inBody && c.CreateOnly) {
			fmt.Fprintf(&lit, "%s: pv.%s, ", GoName(c.Name), GoName(c.Name))
			continue
		}
		crf, ok := g.resp[Join(a.Path+"[]", c.respPath())]
		if !ok {
			continue
		}
		cf, inBody := lookup(g.body, Join(a.Path+"[]", c.Path), variant)
		if c.ResponseOnly {
			cf, inBody = openapi.Field{}, false
		}
		src := crf
		if inBody {
			src = cf
		}
		cd, _ := CodecFor(src)
		val := fromCall(cd, cf, crf, presence{inBody, true}, "v"+strings.TrimPrefix(crf.GoPath, rf.GoPath+"["+ix+"]"))
		if c.EmptyIfAbsent {
			val = "tfconv.EmptyIfNull(" + val + ")" // types.String only: other types fail to compile
		}
		fmt.Fprintf(&lit, "%s: %s, ", GoName(c.Name), val)
	}
	return lit.String()
}

// loopGuard is the loop variable and the open and close text of the element filter of a list read.
type loopGuard struct {
	loopVar, open, closeIf string
}

// listLoopGuard returns the element filter of a list read: the position split.
func (g *resolver) listLoopGuard(lc listCtx, open, closeIf string) (loopGuard, error) {
	a := lc.a
	loopVar := "_"
	if len(a.ReadWhen) > 0 {
		if a.ReadIndex != "" || a.ReadMatch != "" {
			return loopGuard{}, fmt.Errorf("%s: read_when and the other read options are exclusive", a.Name)
		}
		cond, err := g.readWhen(a)
		if err != nil {
			return loopGuard{}, err
		}
		return loopGuard{loopVar: loopVar, open: "\t\tif " + cond + " {\n", closeIf: "\t\t}\n"}, nil
	}
	if a.ReadIndex != "" && a.ReadMatch == "" {
		// Position split: the API lists the cloned disk first. Reading by position is a shortcut for matching by UUID.
		loopVar = "k"
		cond := map[string]string{"first": "k == 0", "rest": "k > 0"}[a.ReadIndex]
		open = fmt.Sprintf("\t\tif %s {\n", cond)
		closeIf = "\t\t}\n"
	}
	return loopGuard{loopVar: loopVar, open: open, closeIf: closeIf}, nil
}

// readWhen returns the condition that keeps the response elements whose read_when fields have their values.
// Each field must be a plain, non-pointer string field of the element.
func (g *resolver) readWhen(a AttributeConfig) (string, error) {
	keys := slices.Sorted(maps.Keys(a.ReadWhen))
	conds := make([]string, 0, len(keys))
	for _, k := range keys {
		crf, ok := g.resp[Join(a.Path+"[]", k)]
		if !ok || crf.IsPointer || crf.Kind != openapi.Scalar || crf.Type != "string" || strings.Contains(k, ".") {
			return "", fmt.Errorf("%s: read_when field %s must be a plain, non-pointer string field of the response element", a.Name, k)
		}
		conds = append(conds, fmt.Sprintf("string(v%s) == %q", crf.GoPath[strings.LastIndex(crf.GoPath, "."):], a.ReadWhen[k]))
	}
	return strings.Join(conds, " && "), nil
}

// listFrom emits the read conversion of a list: the loop over the response elements.
func (g *resolver) listFrom(lc listCtx, nestedFrom, nestedLit string) error {
	a, rf, ix, name, elem := lc.a, lc.rf, lc.ix, lc.name, lc.elem
	elemsFn, fromFn := lc.elemsFn, lc.fromFn
	inBody, inResp := lc.p.body, lc.p.resp
	guard, src := strings.Join(PointerChecks(g.resp, rf, g.root), " && "), g.root+rf.GoPath
	if rf.IsPointer {
		src = "*" + src
	}
	// create_only children are not read. Keep their values from the prior model, by position.
	createOnly := false
	for _, c := range a.Attributes {
		if _, inBody := lookup(g.body, Join(a.Path+"[]", c.Path), lc.variant); (c.ProviderOnly && !derivedPosition(a, c.Name)) || (inBody && c.CreateOnly) {
			createOnly = true
		}
	}
	if createOnly {
		fmt.Fprintf(&g.from, "\tprev%s := tfconv.%s[%s](ctx, m.%s, diags)\n", name, elemsFn, elem, name)
	}
	// read_match: the element whose key equals (or differs from) the id of the first element of read_match_of.
	open, closeIf := "", ""
	if a.ReadMatch != "" {
		var err error
		open, closeIf, err = g.readMatch(a, name, elem, presence{inBody, inResp})
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(&g.from, readDecl(a), Lower(name), elem)
	if guard != "" {
		fmt.Fprintf(&g.from, "\tif %s {\n", guard)
	}
	guardLoop, err := g.listLoopGuard(lc, open, closeIf)
	if err != nil {
		return err
	}
	loopVar, open, closeIf := guardLoop.loopVar, guardLoop.open, guardLoop.closeIf
	fmt.Fprintf(&g.from, "\tfor %s, v := range %s {\n%s", loopVar, src, open)
	pre, err := g.firstOfReads(a, rf, ix)
	if err != nil {
		return err
	}
	g.from.WriteString(pre)
	g.from.WriteString(nestedFrom)
	if createOnly {
		fmt.Fprintf(&g.from, "\t\tvar pv %s\n\t\tif %[5]s := len(%[2]s); %[5]s < len(prev%[3]s) {\n\t\t\tpv = prev%[4]s[%[5]s]\n\t\t}\n", elem, Lower(name), name, name, ix)
	}
	fmt.Fprintf(&g.from, "\t\t%s = append(%[1]s, %s{%s", Lower(name), elem, g.listLiteral(a, rf, ix, name, lc.variant))
	g.from.WriteString(nestedLit)
	g.from.WriteString("})\n" + closeIf + "\t}\n")
	if guard != "" {
		g.from.WriteString("\t}\n")
	}
	fmt.Fprintf(&g.from, "\tm.%s = tfconv.%s(ctx, %s{}.AttrTypes(), %s, diags)\n", name, fromFn, elem, Lower(name))
	return nil
}

// readDecl is the format of the slice that a list read fills. A block starts empty, so no elements
// read as an empty collection: Terraform sends a block with no elements that way, not as null.
// A type List or Set attribute starts empty too, as the v5 router's static_routes.
func readDecl(a AttributeConfig) string {
	if a.Block != "" || a.Type != "" {
		return "\t%s := []%s{}\n"
	}
	return "\tvar %s []%s\n"
}

// readMatch returns the loop guard of a read_match list and writes the match id into matchPre.
// The guard keeps the elements whose key equals (or differs from) the id of the read_match_of block.
func (g *resolver) readMatch(a AttributeConfig, name, elem string, p presence) (open, closeIf string, err error) {
	if a.ReadMatch != "equal" && a.ReadMatch != "not_equal" {
		return "", "", fmt.Errorf("%s: read_match must be equal or not_equal, not %q", a.Name, a.ReadMatch)
	}
	if a.ReadMatchOf == "" || a.ReadMatchKey == "" || a.ReadIndex != "" || !p.resp {
		return "", "", fmt.Errorf("%s: read_match needs read_match_of, read_match_key, a response, and no other read option", a.Name)
	}
	crf, ok := g.resp[Join(a.Path+"[]", a.ReadMatchKey)]
	if !ok || crf.IsPointer || strings.Contains(a.ReadMatchKey, ".") || strings.Contains(crf.GoPath[strings.LastIndex(crf.GoPath, "."):], "[") {
		return "", "", fmt.Errorf("%s: read_match_key %s must be a plain, non-pointer response field of the element", a.Name, a.ReadMatchKey)
	}
	// The id is taken from the first element of the other block, which is set after create.
	// shortcut: the id is the Go field Id of that block. It is empty before create sets it, so nothing matches.
	fmt.Fprintf(&g.matchPre, "\tvar matchID%[1]s string\n\tif prev := tfconv.Elements[%[2]s%[3]sModel](ctx, m.%[3]s, diags); len(prev) == 1 {\n\t\tmatchID%[1]s = prev[0].Id.ValueString()\n\t}\n",
		name, GoName(g.res.Name), GoName(a.ReadMatchOf))
	// An empty id matches nothing: equal finds no element, not_equal keeps every element.
	field := "v" + crf.GoPath[strings.LastIndex(crf.GoPath, "."):]
	if a.ReadMatch == "equal" {
		open = fmt.Sprintf("\t\tif matchID%s != \"\" && string(%s) == matchID%s {\n", name, field, name)
	} else {
		open = fmt.Sprintf("\t\tif matchID%s == \"\" || string(%s) != matchID%s {\n", name, field, name)
	}
	return open, "\t\t}\n", nil
}
