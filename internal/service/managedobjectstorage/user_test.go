package managedobjectstorage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserDeleteStatus(t *testing.T) {
	for status, wantError := range map[int]bool{
		http.StatusNoContent: false,
		http.StatusNotFound:  false,
		http.StatusConflict:  true,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			ctx := context.Background()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			defer server.Close()

			client, err := v9.NewClientWithResponses(server.URL)
			require.NoError(t, err)
			r := &managedObjectStorageUserResource{client: client}

			schemaResp := &resource.SchemaResponse{}
			r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
			state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
			require.False(t, state.SetAttribute(ctx, path.Root("id"), "0485d477-8d8f-4c97-9bef-731933187538/user").HasError())

			resp := &resource.DeleteResponse{State: state}
			r.Delete(ctx, resource.DeleteRequest{State: state}, resp)
			assert.Equal(t, wantError, resp.Diagnostics.HasError(), resp.Diagnostics)
		})
	}
}
