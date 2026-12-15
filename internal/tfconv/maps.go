package tfconv

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"
)

// SetStringMapPointer writes a known map of strings into dst. An empty map is sent as {}, so the
// API clears it.
func SetStringMapPointer(ctx context.Context, v types.Map, dst **map[string]string, diags *diag.Diagnostics) {
	if !Known(v) {
		return
	}
	m := map[string]string{}
	diags.Append(v.ElementsAs(ctx, &m, false)...)
	*dst = &m
}

// StringMapFromPointer reads a map of strings. A nil v gives an empty map.
func StringMapFromPointer(v *map[string]string) types.Map {
	out := map[string]attr.Value{}
	if v != nil {
		for k, s := range *v {
			out[k] = types.StringValue(s)
		}
	}
	return types.MapValueMust(types.StringType, out)
}

// TimeFrom reads a time as an RFC 3339 string.
func TimeFrom(v time.Time) types.String { return types.StringValue(v.Format(time.RFC3339)) }

// TimeFromPointer reads a time as an RFC 3339 string. A nil v gives a null string.
func TimeFromPointer(v *time.Time) types.String {
	if v == nil {
		return types.StringNull()
	}
	return TimeFrom(*v)
}

// TimeFromNullable reads a time as an RFC 3339 string. An unset or null v gives a null string.
func TimeFromNullable(v nullable.Nullable[time.Time]) types.String {
	x, err := v.Get()
	if err != nil {
		return types.StringNull()
	}
	return TimeFrom(x)
}
