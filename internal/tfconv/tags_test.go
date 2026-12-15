package tfconv_test

import (
	"context"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/tfconv"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type rawTags string

func (r rawTags) MarshalJSON() ([]byte, error) { return []byte(r), nil }

func TestTagsFrom(t *testing.T) {
	t.Parallel()
	known, unknown, null := types.SetValueMust(types.StringType, nil), types.SetUnknown(types.StringType), types.SetNull(types.StringType)
	for name, tc := range map[string]struct {
		raw   rawTags
		prior types.Set
		want  int // element count, -1 for null
	}{
		"object":           {`{"tag":["a","b"]}`, known, 2},
		"list":             {`["a"]`, unknown, 1},
		"null prior":       {`["a"]`, null, -1},
		"empty, unknown":   {`[]`, unknown, -1},
		"empty, known set": {`{"tag":[]}`, known, 0},
	} {
		var d diag.Diagnostics
		got := tfconv.TagsFrom(&tc.raw, tc.prior, &d)
		if d.HasError() || (tc.want < 0) != got.IsNull() || tc.want >= 0 && len(got.Elements()) != tc.want {
			t.Errorf("%s: got %v %v", name, got, d)
		}
	}
}

func TestTagsNoDuplicates(t *testing.T) {
	t.Parallel()
	resp := validator.SetResponse{}
	v := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Web"), types.StringValue("web")})
	tfconv.TagsValidators()[0].ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("tags"), ConfigValue: v}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("want a duplicate error")
	}
}
