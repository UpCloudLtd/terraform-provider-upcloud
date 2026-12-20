package database

import (
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

const integrationTypeDescription = "Type of the integration. Available types are `logs`, `prometheus` and `rsyslog`."

func unexpectedStatusDetail(statusCode int, body []byte) string {
	return fmt.Sprintf("Unexpected API status code %d (%s): %s", statusCode, http.StatusText(statusCode), string(body))
}

func propString(props map[string]any, key string) (string, bool) {
	s, ok := props[key].(string)
	return s, ok
}

func propInt64(props map[string]any, key string) (int64, bool) {
	switch n := props[key].(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	default:
		return 0, false
	}
}

func propBool(props map[string]any, key string) (bool, bool) {
	b, ok := props[key].(bool)
	return b, ok
}

// stringOrPrior returns the value of the key from the API properties, or the prior value if the API does not return it.
func stringOrPrior(props map[string]any, key string, prior types.String) types.String {
	if s, ok := propString(props, key); ok {
		return types.StringValue(s)
	}
	return prior
}

func int64OrPrior(props map[string]any, key string, prior types.Int64) types.Int64 {
	if n, ok := propInt64(props, key); ok {
		return types.Int64Value(n)
	}
	return prior
}

// optionalString returns the value of the key from the API properties for an optional attribute. The API might return
// empty strings for fields that are not set, which are mapped to null if the attribute is null in the prior value.
func optionalString(props map[string]any, key string, prior types.String) types.String {
	s, ok := propString(props, key)
	if !ok || (s == "" && prior.IsNull()) {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// secretString returns the prior value of a secret attribute if it is set, because the API might not return, or might
// normalize, secret values. If the prior value is null (import or a value set outside Terraform), the value from the API is used.
func secretString(props map[string]any, key string, prior types.String) types.String {
	if !prior.IsNull() {
		return prior
	}
	return optionalString(props, key, prior)
}

func setString(props map[string]any, key string, v types.String) {
	if !v.IsNull() && !v.IsUnknown() {
		props[key] = v.ValueString()
	}
}

func setInt64(props map[string]any, key string, v types.Int64) {
	if !v.IsNull() && !v.IsUnknown() {
		props[key] = v.ValueInt64()
	}
}

func setBool(props map[string]any, key string, v types.Bool) {
	if !v.IsNull() && !v.IsUnknown() {
		props[key] = v.ValueBool()
	}
}
