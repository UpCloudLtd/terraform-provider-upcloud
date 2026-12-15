package tfconv

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TagsFrom reads the server tags, which the API sends as a list or as {"tag": [...]}.
// A null prior stays null, so an unmanaged attribute does not show the tags.
// An unknown prior with no tags becomes null.
func TagsFrom[T json.Marshaler](t *T, prior types.Set, diags *diag.Diagnostics) types.Set {
	if prior.IsNull() {
		return types.SetNull(types.StringType)
	}
	var tags []string
	if t != nil {
		raw, err := (*t).MarshalJSON()
		var obj struct {
			Tag []string `json:"tag"`
		}
		if err == nil && json.Unmarshal(raw, &tags) != nil {
			err = json.Unmarshal(raw, &obj)
			tags = obj.Tag
		}
		if err != nil {
			diags.AddError("Invalid server tags", err.Error())
			return types.SetNull(types.StringType)
		}
	}
	if len(tags) == 0 && prior.IsUnknown() {
		return types.SetNull(types.StringType)
	}
	elems := make([]attr.Value, 0, len(tags))
	for _, tag := range tags {
		elems = append(elems, types.StringValue(tag))
	}
	return types.SetValueMust(types.StringType, elems)
}

// Tags returns the known, non-empty tags of a set. Null and unknown give none.
func Tags(v types.Set) []string {
	var tags []string
	for _, e := range v.Elements() {
		if s, ok := e.(types.String); ok && s.ValueString() != "" {
			tags = append(tags, s.ValueString())
		}
	}
	return tags
}

// TagsPlan preserves prior tags when the planned value is unknown.
func TagsPlan() []planmodifier.Set { return []planmodifier.Set{setplanmodifier.UseStateForUnknown()} }

// TagsValidators rejects case-insensitive duplicate tags.
func TagsValidators() []validator.Set { return []validator.Set{noDuplicateTags{}} }

type noDuplicateTags struct{}

func (noDuplicateTags) Description(context.Context) string {
	return "tags can not contain case-insensitive duplicates"
}

func (v noDuplicateTags) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (noDuplicateTags) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	seen := map[string]string{}
	var duplicates []string
	for _, tag := range Tags(req.ConfigValue) {
		if prev, ok := seen[strings.ToLower(tag)]; ok {
			duplicates = append(duplicates, fmt.Sprintf("%s = %s", prev, tag))
		}
		seen[strings.ToLower(tag)] = tag
	}
	if len(duplicates) != 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid tags",
			fmt.Sprintf("tags can not contain case-insensitive duplicates (%s)", strings.Join(duplicates, ", ")))
	}
}
