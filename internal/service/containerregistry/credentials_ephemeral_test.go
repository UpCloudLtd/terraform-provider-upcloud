package containerregistry_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/service/containerregistry"
	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// TestContainerRegistryCredentialsOpen checks that Open reads the credentials of the registry from the API.
func TestContainerRegistryCredentialsOpen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var mu sync.Mutex
	var paths []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"docker_login_command":"docker login","password":"s3cret-pass","registry_url":"registry.example","username":"admin"}`))
	}))
	t.Cleanup(ts.Close)
	c, err := upcloud.NewClientWithResponses(ts.URL, upcloud.WithHTTPClient(ts.Client()))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := containerregistry.NewContainerRegistryCredentialsEphemeralResource().(ephemeral.EphemeralResourceWithConfigure)
	if !ok {
		t.Fatal("credentials must be an ephemeral resource that accepts a client")
	}
	var cfgResp ephemeral.ConfigureResponse
	r.Configure(ctx, ephemeral.ConfigureRequest{ProviderData: utils.ServiceWithV9Client{V9Client: c}}, &cfgResp)
	if cfgResp.Diagnostics.HasError() {
		t.Fatal(cfgResp.Diagnostics)
	}
	var sr ephemeral.SchemaResponse
	r.Schema(ctx, ephemeral.SchemaRequest{}, &sr)
	sch := sr.Schema
	in := containerregistry.ContainerRegistryCredentialsModel{RegistryId: types.StringValue(registryID)}
	cfg := tfsdk.State{Schema: containerregistry.ContainerRegistryCredentialsSchema(), Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	if d := cfg.Set(ctx, &in); d.HasError() {
		t.Fatal(d)
	}
	or := ephemeral.OpenResponse{Result: tfsdk.EphemeralResultData{Schema: sch, Raw: cfg.Raw}}
	r.Open(ctx, ephemeral.OpenRequest{Config: tfsdk.Config{Schema: sch, Raw: cfg.Raw}}, &or)
	if or.Diagnostics.HasError() {
		t.Fatal(or.Diagnostics)
	}
	var out containerregistry.ContainerRegistryCredentialsModel
	if d := or.Result.Get(ctx, &out); d.HasError() {
		t.Fatal(d)
	}
	if out.Password.ValueString() != "s3cret-pass" || out.Username.ValueString() != "admin" {
		t.Fatalf("credentials: %+v", out)
	}
	mu.Lock()
	got := paths
	mu.Unlock()
	if len(got) != 1 || !strings.Contains(got[0], "/container-registry/"+registryID+"/credentials") {
		t.Fatalf("requests: %q", got)
	}
}
