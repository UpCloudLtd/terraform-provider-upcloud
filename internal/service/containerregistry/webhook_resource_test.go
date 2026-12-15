package containerregistry_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/service/containerregistry"
	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// TestContainerRegistryWebhookSecretNotInState checks that the secret goes to the create request, and
// that the state after create does not hold it.
func TestContainerRegistryWebhookSecretNotInState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var mu sync.Mutex
	var bodies []string
	const hook = `{"name":"hook-1","url":"https://example.com/hook","headers":{},"created_at":"2026-01-01T00:00:00Z","created_by":"admin","updated_at":"2026-01-01T00:00:00Z"}`
	const list = `{"webhooks":[` + hook + `]}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		if r.Method == http.MethodPost {
			bodies = append(bodies, string(body))
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if isRegistryGet(r) {
			_, _ = w.Write([]byte(registryRunningJSON))
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(list))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(hook))
	}))
	t.Cleanup(ts.Close)
	c, err := upcloud.NewClientWithResponses(ts.URL, upcloud.WithHTTPClient(ts.Client()))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := containerregistry.NewContainerRegistryWebhookResource().(resource.ResourceWithConfigure)
	if !ok {
		t.Fatal("webhook resource must accept a client")
	}
	var cfgResp resource.ConfigureResponse
	r.Configure(ctx, resource.ConfigureRequest{ProviderData: utils.ServiceWithV9Client{V9Client: c}}, &cfgResp)
	if cfgResp.Diagnostics.HasError() {
		t.Fatal(cfgResp.Diagnostics)
	}
	sch := containerregistry.ContainerRegistryWebhookSchema()
	typ := sch.Type().TerraformType(ctx)
	m := containerregistry.ContainerRegistryWebhookModel{
		Headers: types.MapNull(types.StringType), Name: types.StringValue("hook-1"), Url: types.StringValue("https://example.com/hook"),
		SecretWo: types.StringValue("hook-secret-value"), SecretWoVersion: types.Int64Value(1), RegistryId: types.StringValue(registryID),
		CreatedAt: types.StringUnknown(), CreatedBy: types.StringUnknown(), UpdatedAt: types.StringUnknown(), Id: types.StringUnknown(),
	}
	cfgState := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(typ, nil)}
	if d := cfgState.Set(ctx, &m); d.HasError() {
		t.Fatal(d)
	}
	plan := m
	plan.SecretWo = types.StringNull()
	planState := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(typ, nil)}
	if d := planState.Set(ctx, &plan); d.HasError() {
		t.Fatal(d)
	}
	cr := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Config: tfsdk.Config{Schema: sch, Raw: cfgState.Raw}, Plan: tfsdk.Plan{Schema: sch, Raw: planState.Raw}}, &cr)
	if cr.Diagnostics.HasError() {
		t.Fatal(cr.Diagnostics)
	}
	mu.Lock()
	got := append([]string(nil), bodies...)
	mu.Unlock()
	if len(got) != 1 || !strings.Contains(got[0], "hook-secret-value") {
		t.Fatalf("create bodies: %q", got)
	}
	if strings.Contains(cr.State.Raw.String(), "hook-secret-value") {
		t.Fatal("the webhook secret is in the state after create")
	}
}

// TestContainerRegistryWebhookVersionReplaces checks that a change of secret_wo_version plans a replace.
func TestContainerRegistryWebhookVersionReplaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	attr, ok := containerregistry.ContainerRegistryWebhookSchema().Attributes["secret_wo_version"].(schema.Int64Attribute)
	if !ok {
		t.Fatal("secret_wo_version must be an Int64 attribute")
	}
	sch := containerregistry.ContainerRegistryWebhookSchema()
	typ := sch.Type().TerraformType(ctx)
	model := func(version int64) containerregistry.ContainerRegistryWebhookModel {
		return containerregistry.ContainerRegistryWebhookModel{
			Headers: types.MapNull(types.StringType), Name: types.StringValue("hook-1"), Url: types.StringValue("https://example.com/hook"),
			SecretWoVersion: types.Int64Value(version), RegistryId: types.StringValue(registryID), Id: types.StringValue(registryID + "/hook-1"),
			CreatedAt: types.StringValue("2026-01-01T00:00:00Z"), CreatedBy: types.StringValue("admin"), UpdatedAt: types.StringValue("2026-01-01T00:00:00Z"),
		}
	}
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(typ, nil)}
	if d := state.Set(ctx, new(model(1))); d.HasError() {
		t.Fatal(d)
	}
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(typ, nil)}
	if d := plan.Set(ctx, new(model(2))); d.HasError() {
		t.Fatal(d)
	}
	req := planmodifier.Int64Request{
		Path:        path.Root("secret_wo_version"),
		StateValue:  types.Int64Value(1),
		PlanValue:   types.Int64Value(2),
		ConfigValue: types.Int64Value(2),
		State:       state,
		Plan:        plan,
	}
	var resp planmodifier.Int64Response
	for _, mod := range attr.PlanModifiers {
		mod.PlanModifyInt64(ctx, req, &resp)
	}
	if !resp.RequiresReplace {
		t.Fatal("a version change must plan a replace")
	}
}
