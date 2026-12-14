package tfconv_test

import (
	"context"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/tfconv"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestLabelsTo(t *testing.T) {
	t.Parallel()
	var d diag.Diagnostics
	var got []upcloud.ServerLabel
	m := types.MapValueMust(types.StringType, map[string]attr.Value{"b": types.StringValue("2"), "a": types.StringValue("1")})
	tfconv.SetLabels(context.Background(), m, &got, &d)
	if d.HasError() || len(got) != 2 || got[0] != (upcloud.ServerLabel{Key: "a", Value: "1"}) || got[1].Key != "b" {
		t.Fatalf("got %+v %v", got, d)
	}
}

func TestLabelsFromPointers(t *testing.T) {
	t.Parallel()
	k, v, sys := "env", "prod", "_sys"
	type pl = struct {
		Key   *string `json:"key,omitempty"`
		Value *string `json:"value,omitempty"`
	}
	got := tfconv.LabelsFromPointers([]pl{{Key: &k, Value: &v}, {Value: &v}, {Key: &sys, Value: &v}, {Key: &v}})
	want := types.MapValueMust(types.StringType, map[string]attr.Value{"env": types.StringValue("prod"), "prod": types.StringValue("")})
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestLabelsPlanNullConfig(t *testing.T) {
	t.Parallel()
	resp := planmodifier.MapResponse{PlanValue: types.MapUnknown(types.StringType)}
	tfconv.LabelsPlan()[0].PlanModifyMap(context.Background(), planmodifier.MapRequest{ConfigValue: types.MapNull(types.StringType)}, &resp)
	if !resp.PlanValue.Equal(tfconv.NoLabels()) {
		t.Fatalf("plan %v, want an empty map", resp.PlanValue)
	}
}

func TestLabelsValidators(t *testing.T) {
	t.Parallel()
	for key, ok := range map[string]bool{"env": true, "e": false, "_sys": false} {
		var d diag.Diagnostics
		v := types.MapValueMust(types.StringType, map[string]attr.Value{key: types.StringValue("x")})
		for _, val := range tfconv.LabelsValidators() {
			resp := validator.MapResponse{}
			val.ValidateMap(context.Background(), validator.MapRequest{Path: path.Root("labels"), ConfigValue: v}, &resp)
			d.Append(resp.Diagnostics...)
		}
		if d.HasError() == ok {
			t.Errorf("key %q: errors %v, want ok %v", key, d, ok)
		}
	}
}
