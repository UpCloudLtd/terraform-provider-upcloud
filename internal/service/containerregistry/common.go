package containerregistry

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"
)

type labelItem = struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// labelList is the label list of a registry create or modify request.
type labelList = []labelItem

// responseLabels is the label list of a registry response, where key and value are optional.
type responseLabel = struct {
	Key   *string `json:"key,omitempty"`
	Value *string `json:"value,omitempty"`
}

type responseLabels = []responseLabel

// isKnown reports whether v has a value: it is neither null nor unknown.
func isKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// parseUUID parses s. It adds an error to diags when s is not a UUID.
func parseUUID(s string, diags *diag.Diagnostics) uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		diags.AddError("Invalid UUID", fmt.Sprintf("%q is not a UUID: %s", s, err))
	}
	return id
}

// splitID splits a child resource id into the registry UUID and the child key.
// It adds an error to diags when id is not REGISTRY_UUID/KEY.
func splitID(id string, diags *diag.Diagnostics) (registry uuid.UUID, key string) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		diags.AddError("Invalid ID", fmt.Sprintf("want REGISTRY_UUID/KEY, got %q", id))
		return uuid.UUID{}, ""
	}
	var parent string
	diags.Append(utils.UnmarshalIDDiag(id, &parent, &key)...)
	if diags.HasError() {
		return uuid.UUID{}, ""
	}
	return parseUUID(parent, diags), key
}

// addStatusError adds an error for an API response with an unexpected status.
func addStatusError(diags *diag.Diagnostics, summary, status string, body []byte) {
	diags.AddError(summary, fmt.Sprintf("API returned unexpected status %s: %s", status, body))
}

// isSuccess reports whether status is a 2xx status.
func isSuccess(status int) bool {
	return status >= 200 && status <= 299
}

func timeValue(t time.Time) types.String {
	return types.StringValue(t.Format(time.RFC3339))
}

func nullableTimeValue(v nullable.Nullable[time.Time]) types.String {
	t, err := v.Get()
	if err != nil {
		return types.StringNull()
	}
	return timeValue(t)
}

func nullableStringValue[T ~string](v nullable.Nullable[T]) types.String {
	s, err := v.Get()
	if err != nil {
		return types.StringNull()
	}
	return types.StringValue(string(s))
}

func intPointerValue(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// stringPointer returns nil for a null or unknown v.
func stringPointer[T ~string](v types.String) *T {
	s := utils.ValueStringOrNil(v)
	if s == nil {
		return nil
	}
	value := T(*s)
	return &value
}

// expandLabels returns the labels of v as a request list. An empty map clears the labels.
func expandLabels(ctx context.Context, v types.Map, diags *diag.Diagnostics) *labelList {
	var m map[string]string
	diags.Append(v.ElementsAs(ctx, &m, false)...)
	out := utils.LabelsMapToSliceFn(m, func(k, value string) labelItem {
		return labelItem{Key: k, Value: value}
	})
	return &out
}

// flattenLabels reads the user labels of a response. It skips system labels, whose keys start
// with an underscore, and labels without a key.
func flattenLabels(l *responseLabels) types.Map {
	if l == nil {
		return types.MapValueMust(types.StringType, map[string]attr.Value{})
	}
	m := utils.LabelsSliceToMapFn(*l, responseLabelValues)
	values := make(map[string]attr.Value, len(m))
	for k, value := range m {
		values[k] = types.StringValue(value)
	}
	return types.MapValueMust(types.StringType, values)
}

func responseLabelValues(e responseLabel) (string, string) {
	if e.Key == nil {
		return "", ""
	}
	return *e.Key, utils.ValueOrEmpty(e.Value)
}

// expandStringMap returns the map of a known v, or nil.
func expandStringMap(ctx context.Context, v types.Map, diags *diag.Diagnostics) *map[string]string {
	if !isKnown(v) {
		return nil
	}
	m := map[string]string{}
	diags.Append(v.ElementsAs(ctx, &m, false)...)
	return &m
}

// flattenStringMap reads a map of strings. A nil v gives an empty map.
func flattenStringMap(v *map[string]string) types.Map {
	m := map[string]attr.Value{}
	if v != nil {
		for k, s := range *v {
			m[k] = types.StringValue(s)
		}
	}
	return types.MapValueMust(types.StringType, m)
}

// stateSetter is the state of a create or update response.
type stateSetter interface {
	Set(ctx context.Context, val any) diag.Diagnostics
}

// uuidValue returns current when it holds id, in any letter case, so a configured value stays as written.
// Otherwise it returns id.
func uuidValue(current types.String, id uuid.UUID) types.String {
	if parsed, err := uuid.Parse(current.ValueString()); err == nil && parsed == id {
		return current
	}
	return types.StringValue(id.String())
}
