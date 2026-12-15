package tfconv_test

import (
	"context"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/tfconv"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestUUIDFromPreserving(t *testing.T) {
	t.Parallel()
	id := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	configured := types.StringValue(strings.ToUpper("00000000-0000-4000-8000-000000000001"))
	if got := tfconv.UUIDFromPreserving(configured, id); !got.Equal(configured) {
		t.Fatalf("matching UUID spelling became %q", got.ValueString())
	}
	mismatched := types.StringValue("00000000-0000-4000-8000-000000000002")
	if got := tfconv.UUIDFromPreserving(mismatched, id); got.ValueString() != id.String() {
		t.Fatalf("mismatched UUID became %q, want %q", got.ValueString(), id)
	}
}

type onoff string

func TestFalseIfNull(t *testing.T) {
	t.Parallel()
	if got := tfconv.FalseIfNull(types.BoolNull()); !got.Equal(types.BoolValue(false)) {
		t.Fatalf("null: %v", got)
	}
	if got := tfconv.FalseIfNull(types.BoolValue(true)); !got.Equal(types.BoolValue(true)) {
		t.Fatalf("true: %v", got)
	}
}

func TestEmptyIfNull(t *testing.T) {
	t.Parallel()
	if got := tfconv.EmptyIfNull(types.StringNull()); !got.Equal(types.StringValue("")) {
		t.Fatalf("null must become empty, got %v", got)
	}
	if got := tfconv.EmptyIfNull(types.StringValue("maxiops")); !got.Equal(types.StringValue("maxiops")) {
		t.Fatalf("a value must pass through, got %v", got)
	}
}

func TestListOr(t *testing.T) {
	t.Parallel()
	if got := tfconv.ListOr(types.List{}, types.StringType); !got.IsNull() || got.ElementType(context.Background()) == nil {
		t.Fatal("a zero list must become a typed null list")
	}
	known := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("k")})
	if got := tfconv.ListOr(known, types.StringType); !got.Equal(known) {
		t.Fatal("a known list must pass through")
	}
}

func TestManagedTitle(t *testing.T) {
	t.Parallel()
	var got string
	tfconv.SetManagedTitle(&got, types.StringValue("web"), types.StringValue("h"))
	if got != "web" {
		t.Fatalf("set title: got %q", got)
	}
	tfconv.SetManagedTitle(&got, types.StringValue(""), types.StringValue("h.example.com"))
	if got != "h.example.com (managed by terraform)" {
		t.Fatalf("empty title: got %q", got)
	}
	long := strings.Repeat("a", 300)
	tfconv.SetManagedTitle(&got, types.StringNull(), types.StringValue(long))
	if len(got) != 257 || !strings.HasSuffix(got, "… (managed by terraform)") {
		t.Fatalf("long hostname: got %d bytes %q", len(got), got)
	}
}

func TestCodecs(t *testing.T) {
	t.Parallel()
	var p *onoff
	tfconv.SetOnOffPointer(&p, types.BoolNull())
	if p != nil {
		t.Fatal("null bool must leave the field unset")
	}
	tfconv.SetOnOffPointer(&p, types.BoolValue(false))
	if *p != "off" {
		t.Fatalf("got %q", *p)
	}
	if !tfconv.OnOffFromPointer(p).Equal(types.BoolValue(false)) || !tfconv.OnOffFromPointer[onoff](nil).IsNull() {
		t.Fatal("OnOffFromPointer")
	}

	var b *bool
	tfconv.SetBoolPointer(&b, types.BoolNull())
	if b != nil || !tfconv.BoolFromPointer(b).IsNull() {
		t.Fatal("null bool must leave the field unset and read as null")
	}
	tfconv.SetBoolPointer(&b, types.BoolValue(false))
	if b == nil || !tfconv.BoolFromPointer(b).Equal(types.BoolValue(false)) {
		t.Fatal("BoolFromPointer")
	}

	var diags diag.Diagnostics
	if !tfconv.IntStringFrom("4", &diags).Equal(types.Int64Value(4)) || diags.HasError() {
		t.Fatal("IntStringFrom")
	}
	if tfconv.IntStringFrom("x", &diags); !diags.HasError() {
		t.Fatal("bad number must add an error")
	}
}

func TestSetRoundTrip(t *testing.T) {
	t.Parallel()
	type elem struct {
		Key string `tfsdk:"key"`
	}
	ctx := context.Background()
	var diags diag.Diagnostics
	attrTypes := map[string]attr.Type{"key": types.StringType}
	s := tfconv.SetFrom(ctx, attrTypes, []elem{{Key: "a"}, {Key: "b"}}, &diags)
	if diags.HasError() || s.IsNull() {
		t.Fatalf("SetFrom: %v", diags)
	}
	got := tfconv.SetElements[elem](ctx, s, &diags)
	if diags.HasError() || len(got) != 2 {
		t.Fatalf("SetElements: %v %v", got, diags)
	}
	if !tfconv.SetFrom[elem](ctx, attrTypes, nil, &diags).IsNull() {
		t.Fatal("nil slice must give a null set")
	}
	if tfconv.SetElements[elem](ctx, types.SetNull(types.ObjectType{AttrTypes: attrTypes}), &diags) != nil {
		t.Fatal("null set must give nil")
	}
}

func TestRequiredSetNeedsOneElement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	objT := types.ObjectType{AttrTypes: map[string]attr.Type{"key": types.StringType}}
	one := types.SetValueMust(objT, []attr.Value{types.ObjectValueMust(objT.AttrTypes, map[string]attr.Value{"key": types.StringValue("a")})})
	empty := types.SetValueMust(objT, []attr.Value{})
	for _, tc := range []struct {
		name string
		v    types.Set
		fail bool
	}{{"one", one, false}, {"empty", empty, true}} {
		var resp validator.SetResponse
		tfconv.RequiredSet()[0].ValidateSet(ctx, validator.SetRequest{ConfigValue: tc.v}, &resp)
		if resp.Diagnostics.HasError() != tc.fail {
			t.Errorf("%s: error=%v, want %v", tc.name, resp.Diagnostics.HasError(), tc.fail)
		}
	}
}

func TestGrowAppends(t *testing.T) {
	t.Parallel()
	var s []int
	a := tfconv.Grow(&s, 2)
	a[0], a[1] = 1, 2
	b := tfconv.Grow(&s, 1)
	b[0] = 3
	if len(s) != 3 || s[0] != 1 || s[1] != 2 || s[2] != 3 || len(a) != 2 || len(b) != 1 {
		t.Fatalf("Grow must append: s=%v a=%v b=%v", s, a, b)
	}
}

func TestDefaults(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var b defaults.BoolResponse
	tfconv.DefaultBool(false).DefaultBool(ctx, defaults.BoolRequest{}, &b)
	if b.PlanValue != types.BoolValue(false) {
		t.Fatalf("bool default = %v", b.PlanValue)
	}
	var s defaults.StringResponse
	tfconv.DefaultString("none").DefaultString(ctx, defaults.StringRequest{}, &s)
	if s.PlanValue != types.StringValue("none") {
		t.Fatalf("string default = %v", s.PlanValue)
	}
}

func TestStringSet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var diags diag.Diagnostics
	set := tfconv.StringSetFrom(ctx, []string{"read", "create"}, &diags)
	if diags.HasError() || set.Equal(types.SetNull(types.StringType)) {
		t.Fatalf("from: %v %v", set, diags)
	}
	var dst []string
	tfconv.SetStringSet(ctx, &dst, set, &diags)
	if diags.HasError() || len(dst) != 2 {
		t.Fatalf("to: %v %v", dst, diags)
	}
	var ptr *[]string
	tfconv.SetStringSetPointer(ctx, &ptr, set, &diags)
	if ptr == nil || len(*ptr) != 2 {
		t.Fatalf("pointer: %v", ptr)
	}
	if !tfconv.StringSetFrom[string](ctx, nil, &diags).IsNull() {
		t.Fatal("nil must give a null set")
	}
	dst = nil
	tfconv.SetStringSet(ctx, &dst, types.SetNull(types.StringType), &diags)
	if dst != nil {
		t.Fatalf("null must send nothing: %v", dst)
	}
}

func TestStringList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var diags diag.Diagnostics
	var dst []string
	tfconv.SetStringList(ctx, &dst, types.ListValueMust(types.StringType, []attr.Value{types.StringValue("k1")}), &diags)
	if diags.HasError() || len(dst) != 1 || dst[0] != "k1" {
		t.Fatalf("list: %v %v", dst, diags)
	}
	dst = nil
	tfconv.SetStringList(ctx, &dst, types.ListValueMust(types.StringType, []attr.Value{}), &diags)
	tfconv.SetStringList(ctx, &dst, types.ListNull(types.StringType), &diags)
	if dst != nil {
		t.Fatalf("empty and null must send nothing: %v", dst)
	}
}

func TestSortedList(t *testing.T) {
	t.Parallel()
	var d diag.Diagnostics
	got := tfconv.SortedList(types.StringType, []attr.Value{types.StringValue("b"), types.StringValue("a")}, &d)
	if want := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a"), types.StringValue("b")}); !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if empty := tfconv.SortedList(types.StringType, nil, &d); empty.IsNull() || len(empty.Elements()) != 0 || d.HasError() {
		t.Fatalf("nil must give an empty list: %v %v", empty, d)
	}
}

func TestStringChecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		check tfconv.StringCheck
		in    string
		want  bool
	}{
		{tfconv.CIDR, "10.0.0.0/24", true},
		{tfconv.CIDR, "2001:db8::/32", true},
		{tfconv.CIDR, "10.0.0.1", false},
		{tfconv.Nexthop, "10.0.0.1", true},
		{tfconv.Nexthop, "2001:db8::1", true},
		{tfconv.Nexthop, "no-nexthop", true},
		{tfconv.Nexthop, "10.0.0.0/24", false},
		{tfconv.Nexthop, "", false},
		{tfconv.IPOrEmpty, "10.0.0.1", true},
		{tfconv.IPOrEmpty, "", true},
		{tfconv.IPOrEmpty, "10.0.0.0/24", false},
		{tfconv.IPOrEmpty, "fe80::1%eth0", true},
		{tfconv.PortOrEmpty, "22", true},
		{tfconv.PortOrEmpty, "65535", true},
		{tfconv.PortOrEmpty, "", true},
		{tfconv.PortOrEmpty, "0", false},
		{tfconv.PortOrEmpty, "65536", false},
		{tfconv.PortOrEmpty, "ssh", false},
	} {
		var resp validator.StringResponse
		tfconv.ValidString(tc.check)[0].ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(tc.in)}, &resp)
		if got := !resp.Diagnostics.HasError(); got != tc.want {
			t.Errorf("%d(%q) = %v, want %v", tc.check, tc.in, got, tc.want)
		}
	}
	var resp validator.StringResponse
	tfconv.CIDR.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, &resp)
	if resp.Diagnostics.HasError() {
		t.Error("an unknown value must pass")
	}
}
