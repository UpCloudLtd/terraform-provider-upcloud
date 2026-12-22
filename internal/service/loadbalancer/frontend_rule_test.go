package loadbalancer

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func TestFrontendRuleMatcherLimit(t *testing.T) {
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	(&frontendRuleResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	matchersBlock := schemaResp.Schema.Blocks["matchers"].(schema.ListNestedBlock)
	matchers := matchersBlock.NestedObject.Blocks

	listWithSize := func(size int) types.List {
		values := make([]types.String, size)
		for i := range values {
			values[i] = types.StringValue("matcher")
		}
		list, diags := types.ListValueFrom(ctx, types.StringType, values)
		require.False(t, diags.HasError())
		return list
	}

	for name, block := range matchers {
		t.Run(name, func(t *testing.T) {
			matcherList := block.(schema.ListNestedBlock)
			require.Len(t, matcherList.Validators, 1)

			validate := func(size int) validator.ListResponse {
				response := validator.ListResponse{}
				matcherList.Validators[0].ValidateList(ctx, validator.ListRequest{
					ConfigValue: listWithSize(size),
				}, &response)
				return response
			}

			require.False(t, validate(maxFrontendRuleMatcherCount).Diagnostics.HasError())
			require.True(t, validate(maxFrontendRuleMatcherCount+1).Diagnostics.HasError())
		})
	}
}
