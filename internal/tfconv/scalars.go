package tfconv

import (
	"encoding/json"
	"strconv"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Request side: Terraform value -> v9 field.

func SetString[T ~string](dst *T, v types.String) { *dst = T(v.ValueString()) }

func SetStringPointer[T ~string](dst **T, v types.String) {
	if Known(v) {
		x := T(v.ValueString())
		*dst = &x
	}
}

func SetInt[T ~int | ~int32 | ~int64](dst *T, v types.Int64) { *dst = T(v.ValueInt64()) }

func SetIntPointer[T ~int | ~int32 | ~int64](dst **T, v types.Int64) {
	if Known(v) {
		x := T(v.ValueInt64())
		*dst = &x
	}
}

func SetBool[T ~bool](dst *T, v types.Bool) { *dst = T(v.ValueBool()) }

func SetBoolPointer[T ~bool](dst **T, v types.Bool) {
	if Known(v) {
		x := T(v.ValueBool())
		*dst = &x
	}
}

// Boolean string codecs. The API sends booleans as "on"/"off" or "yes"/"no".

func boolStr[T ~string](v types.Bool, yes, no T) *T {
	if !Known(v) {
		return nil
	}
	x := no
	if v.ValueBool() {
		x = yes
	}
	return &x
}

func fromBoolStr[T ~string](v *T, yes T) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v == yes)
}

func SetOnOffPointer[T ~string](dst **T, v types.Bool) {
	if x := boolStr[T](v, "on", "off"); x != nil {
		*dst = x
	}
}

func SetYesNo[T ~string](dst *T, v types.Bool) {
	if x := boolStr[T](v, "yes", "no"); x != nil {
		*dst = *x
	}
}

func SetYesNoPointer[T ~string](dst **T, v types.Bool) {
	if x := boolStr[T](v, "yes", "no"); x != nil {
		*dst = x
	}
}

// SetUUID body fields. v9 uses aliases of openapi_types.UUID = [uuid.UUID].

func SetUUID[T ~[16]byte](dst *T, v types.String, diags *diag.Diagnostics) {
	*dst = T(ParseUUID(v, diags))
}

func SetUUIDPointer[T ~[16]byte](dst **T, v types.String, diags *diag.Diagnostics) {
	if Known(v) {
		x := T(ParseUUID(v, diags))
		*dst = &x
	}
}

// ParseUUID parses a path parameter. v9 path parameter types such as
// DeleteServerUuid are aliases of openapi_types.UUID = [uuid.UUID], so the
// result passes to <OpId>WithResponse without a v9 type name.
func ParseUUID(v types.String, diags *diag.Diagnostics) uuid.UUID {
	u, err := uuid.Parse(v.ValueString())
	if err != nil {
		diags.AddError("Invalid SetUUID", err.Error())
	}
	return u
}

// Unions. oapi-codegen gives each union MarshalJSON and UnmarshalJSON over raw
// JSON, so one helper maps any union to one Terraform scalar without naming
// the variant types. Resource YAML picks this mapping per union.

type unmarshaler[T any] interface {
	*T
	json.Unmarshaler
}

// SetUnionStringPointer sends a string as the union's JSON value.
func SetUnionStringPointer[T any, PT unmarshaler[T]](dst **T, v types.String, diags *diag.Diagnostics) {
	if !Known(v) {
		return
	}
	x := new(T)
	if setUnion(PT(x), v.ValueString(), diags) {
		*dst = x
	}
}

// SetUnionString sends a string as a required union's JSON value, for example a route next hop.
func SetUnionString[T any, PT unmarshaler[T]](dst *T, v types.String, diags *diag.Diagnostics) {
	if Known(v) {
		setUnion(PT(dst), v.ValueString(), diags)
	}
}

// SetUnionInt sends a number as the union's JSON value, for example storage size.
func SetUnionInt[T any, PT unmarshaler[T]](dst *T, v types.Int64, diags *diag.Diagnostics) {
	if Known(v) {
		setUnion(PT(dst), v.ValueInt64(), diags)
	}
}

// SetUnionIntPointer sends a number as an optional union's JSON value, for example a new storage size.
func SetUnionIntPointer[T any, PT unmarshaler[T]](dst **T, v types.Int64, diags *diag.Diagnostics) {
	if !Known(v) {
		return
	}
	x := new(T)
	if setUnion(PT(x), v.ValueInt64(), diags) {
		*dst = x
	}
}

func setUnion(dst json.Unmarshaler, v any, diags *diag.Diagnostics) bool {
	b, err := json.Marshal(v)
	if err == nil {
		err = dst.UnmarshalJSON(b)
	}
	if err != nil {
		diags.AddError("Invalid union value", err.Error())
		return false
	}
	return true
}

// UnionStringFromPointer reads a union whose variants are all strings.
func UnionStringFromPointer[T json.Marshaler](v *T, diags *diag.Diagnostics) types.String {
	if v == nil {
		return types.StringNull()
	}
	b, err := (*v).MarshalJSON()
	var s string
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		diags.AddError("Union value is not a string", string(b))
		return types.StringNull()
	}
	return types.StringValue(s)
}

// UnionStringFrom is UnionStringFromPointer for a union that the response always sends.
func UnionStringFrom[T json.Marshaler](v T, diags *diag.Diagnostics) types.String {
	return UnionStringFromPointer(&v, diags)
}

// Response side: v9 field -> Terraform value. T is inferred from the argument.

func StringFrom[T ~string](v T) types.String { return types.StringValue(string(v)) }

func StringFromPointer[T ~string](v *T) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*v))
}

// IntStringFrom is the "number sent as a string" codec.
func IntStringFrom[T ~string](v T, diags *diag.Diagnostics) types.Int64 {
	n, err := strconv.ParseInt(string(v), 10, 64)
	if err != nil {
		diags.AddError("Invalid number from API", err.Error())
		return types.Int64Null()
	}
	return types.Int64Value(n)
}

func IntFrom[T ~int | ~int32 | ~int64](v T) types.Int64 { return types.Int64Value(int64(v)) }

// IntFromPointer reads an optional integer. Nil gives null.
func IntFromPointer[T ~int | ~int32 | ~int64](v *T) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func BoolFrom[T ~bool](v T) types.Bool { return types.BoolValue(bool(v)) }

// BoolFromPointer reads an optional boolean. Nil gives null.
func BoolFromPointer[T ~bool](v *T) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(bool(*v))
}

func OnOffFromPointer[T ~string](v *T) types.Bool { return fromBoolStr[T](v, "on") }

func YesNoFrom[T ~string](v T) types.Bool { return fromBoolStr(&v, "yes") }

func YesNoFromPointer[T ~string](v *T) types.Bool { return fromBoolStr[T](v, "yes") }

func UUIDFrom[T ~[16]byte](v T) types.String { return types.StringValue(uuid.UUID(v).String()) }

func UUIDFromPreserving[T ~[16]byte](prior types.String, v T) types.String {
	if parsed, err := uuid.Parse(prior.ValueString()); err == nil && parsed == uuid.UUID(v) {
		return prior
	}
	return UUIDFrom(v)
}

func UUIDFromPointer[T ~[16]byte](v *T) types.String {
	if v == nil {
		return types.StringNull()
	}
	return UUIDFrom(*v)
}
