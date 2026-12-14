package containerregistry_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/service/containerregistry"
	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	registryID = "04000000-0000-4000-8000-000000000001"
	userName   = "deploy-bot"
)

// userAPI answers the user calls with user, or 404 when user is "". It records each non-read call.
type userAPI struct {
	mu       sync.Mutex
	user     string
	registry string // the registry GET answer; registryRunningJSON when ""
	calls    []string
}

func (f *userAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	if r.Method != http.MethodGet {
		f.calls = append(f.calls, r.Method+" "+r.URL.Path+" "+string(body))
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case isRegistryGet(r) && f.registry != "":
		_, _ = w.Write([]byte(f.registry))
	case isRegistryGet(r):
		_, _ = w.Write([]byte(registryRunningJSON))
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case f.user == "":
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{}`))
	default:
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		_, _ = w.Write([]byte(f.user))
	}
}

// registryRunningJSON answers the registryRunning wait after a user or webhook change.
const registryRunningJSON = `{"uuid":"` + registryID + `","operational_state":"running"}`

// isRegistryGet reports a GET of the registry itself: /1.3/container-registry/{uuid}.
func isRegistryGet(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.Count(r.URL.Path, "/") == 3
}

// userJSON is a user response with the given permissions.
func userJSON(perms string) string {
	return `{"active":true,"created_at":"2026-01-01T00:00:00Z","managed":false,"permissions":` + perms + `,` +
		`"service_uuid":"05000000-0000-4000-8000-000000000001","updated_at":"2026-01-01T00:00:00Z","username":"` + userName + `"}`
}

// sentPermissions returns the permissions of a request body, sorted.
func sentPermissions(t *testing.T, call string) []string {
	t.Helper()
	_, rest, _ := strings.Cut(call, " ")
	_, body, _ := strings.Cut(rest, " ")
	var b struct {
		Permissions []string `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatalf("request body %q: %v", body, err)
	}
	slices.Sort(b.Permissions)
	return b.Permissions
}

func newUserResource(t *testing.T) (resource.Resource, *userAPI) {
	t.Helper()
	f := &userAPI{}
	ts := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(ts.Close)
	c, err := upcloud.NewClientWithResponses(ts.URL, upcloud.WithHTTPClient(ts.Client()))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := containerregistry.NewContainerRegistryUserResource().(resource.ResourceWithConfigure)
	if !ok {
		t.Fatal("user resource must accept a client")
	}
	var resp resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: utils.ServiceWithV9Client{V9Client: c}}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	return r, f
}

func userState(ctx context.Context, t *testing.T, m *containerregistry.ContainerRegistryUserModel) tfsdk.State {
	t.Helper()
	sch := containerregistry.ContainerRegistryUserSchema()
	st := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	if d := st.Set(ctx, m); d.HasError() {
		t.Fatal(d)
	}
	return st
}

func userPerms(perms ...string) types.Set {
	vals := make([]attr.Value, 0, len(perms))
	for _, p := range perms {
		vals = append(vals, types.StringValue(p))
	}
	return types.SetValueMust(types.StringType, vals)
}

// TestContainerRegistryUserLifecycle covers create with a permissions set, read by the parent/child id,
// update of the set and delete. The set order in the requests does not matter.
// TestContainerRegistryUserVolatileTimestamps checks that the plan does not keep the state value
// of a timestamp that the API moves on its own: a password change or a login.
func TestContainerRegistryUserVolatileTimestamps(t *testing.T) {
	t.Parallel()
	sch := containerregistry.ContainerRegistryUserSchema()
	for _, name := range []string{"updated_at", "last_login_at"} {
		a, ok := sch.Attributes[name].(schema.StringAttribute)
		if !ok || len(a.PlanModifiers) != 0 {
			t.Errorf("%s: want a string attribute without plan modifiers, got %#v", name, sch.Attributes[name])
		}
	}
}

func TestContainerRegistryUserLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, f := newUserResource(t)
	sch := containerregistry.ContainerRegistryUserSchema()

	f.user = userJSON(`["read","create"]`)
	m := containerregistry.ContainerRegistryUserModel{
		Description: types.StringNull(), DisplayName: types.StringNull(), Email: types.StringNull(),
		PasswordWo: types.StringValue("change-me-please"), Permissions: userPerms("create", "read"),
		Username: types.StringValue(userName), RegistryId: types.StringValue(registryID),
		CreatedAt: types.StringUnknown(), LastLoginAt: types.StringUnknown(),
		Managed: types.BoolUnknown(), UpdatedAt: types.StringUnknown(), Id: types.StringUnknown(),
	}
	cr := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Config: tfsdk.Config{Schema: sch, Raw: userState(ctx, t, &m).Raw}, Plan: tfsdk.Plan{Schema: sch, Raw: userState(ctx, t, &m).Raw}}, &cr)
	if cr.Diagnostics.HasError() {
		t.Fatal(cr.Diagnostics)
	}
	f.mu.Lock()
	calls := f.calls
	f.calls = nil
	f.mu.Unlock()
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "POST /1.3/container-registry/"+registryID+"/users ") {
		t.Fatalf("create calls: %q", calls)
	}
	if got := sentPermissions(t, calls[0]); !slices.Equal(got, []string{"create", "read"}) {
		t.Fatalf("create sent permissions %v", got)
	}
	var created containerregistry.ContainerRegistryUserModel
	if d := cr.State.Get(ctx, &created); d.HasError() {
		t.Fatal(d)
	}
	if created.Id.ValueString() != registryID+"/"+userName {
		t.Fatalf("id after create: %q", created.Id.ValueString())
	}
	if strings.Contains(cr.State.Raw.String(), "change-me-please") {
		t.Fatal("the password is in the state after create")
	}
	if !created.Permissions.Equal(userPerms("read", "create")) {
		t.Fatalf("permissions after create: %v", created.Permissions)
	}

	// Read by the composite id, as an import does.
	f.user = userJSON(`["read","create","update"]`)
	rr := resource.ReadResponse{State: cr.State}
	r.Read(ctx, resource.ReadRequest{State: cr.State}, &rr)
	if rr.Diagnostics.HasError() {
		t.Fatal(rr.Diagnostics)
	}
	var read containerregistry.ContainerRegistryUserModel
	if d := rr.State.Get(ctx, &read); d.HasError() {
		t.Fatal(d)
	}
	if !read.Permissions.Equal(userPerms("read", "create", "update")) {
		t.Fatalf("permissions after read: %v", read.Permissions)
	}

	// Update: the set shrinks, so the modify request sends the whole new set.
	plan := read
	plan.Permissions = userPerms("create", "read")
	f.user = userJSON(`["read","create"]`)
	ur := resource.UpdateResponse{State: rr.State}
	r.Update(ctx, resource.UpdateRequest{Config: tfsdk.Config{Schema: sch, Raw: userState(ctx, t, &plan).Raw}, Plan: tfsdk.Plan{Schema: sch, Raw: userState(ctx, t, &plan).Raw}, State: rr.State}, &ur)
	if ur.Diagnostics.HasError() {
		t.Fatal(ur.Diagnostics)
	}
	f.mu.Lock()
	calls = f.calls
	f.calls = nil
	f.mu.Unlock()
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "PATCH ") {
		t.Fatalf("update calls: %q", calls)
	}
	if got := sentPermissions(t, calls[0]); !slices.Equal(got, []string{"create", "read"}) {
		t.Fatalf("update sent permissions %v", got)
	}

	dr := resource.DeleteResponse{}
	r.Delete(ctx, resource.DeleteRequest{State: ur.State}, &dr)
	if dr.Diagnostics.HasError() {
		t.Fatal(dr.Diagnostics)
	}
}

// TestContainerRegistryUserCreateOnStoppedRegistry checks that the wait after a user create ends at once
// on a stopped registry, and that the error tells how to start it.
func TestContainerRegistryUserCreateOnStoppedRegistry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, f := newUserResource(t)
	sch := containerregistry.ContainerRegistryUserSchema()
	f.user = userJSON(`["read"]`)
	f.registry = `{"uuid":"` + registryID + `","operational_state":"stopped"}`
	m := containerregistry.ContainerRegistryUserModel{
		Description: types.StringNull(), DisplayName: types.StringNull(), Email: types.StringNull(),
		PasswordWo: types.StringValue("change-me-please"), Permissions: userPerms("read"),
		Username: types.StringValue(userName), RegistryId: types.StringValue(registryID),
		CreatedAt: types.StringUnknown(), LastLoginAt: types.StringUnknown(),
		Managed: types.BoolUnknown(), UpdatedAt: types.StringUnknown(), Id: types.StringUnknown(),
	}
	cr := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Config: tfsdk.Config{Schema: sch, Raw: userState(ctx, t, &m).Raw}, Plan: tfsdk.Plan{Schema: sch, Raw: userState(ctx, t, &m).Raw}}, &cr)
	if !cr.Diagnostics.HasError() {
		t.Fatal("a create on a stopped registry must fail")
	}
	detail := cr.Diagnostics.Errors()[0].Detail()
	if !strings.Contains(detail, `configured_status = "started"`) || !strings.Contains(detail, `"stopped"`) {
		t.Fatalf("error detail must show the state and the hint: %q", detail)
	}
}

// TestContainerRegistryUserPasswordRotation checks that the password endpoint runs only when the
// password_wo_version changes, and that the new password is not kept in the state.
func TestContainerRegistryUserPasswordRotation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, f := newUserResource(t)
	sch := containerregistry.ContainerRegistryUserSchema()
	f.user = userJSON(`["read","create"]`)
	base := containerregistry.ContainerRegistryUserModel{
		Description: types.StringNull(), DisplayName: types.StringNull(), Email: types.StringNull(),
		Permissions: userPerms("create", "read"), Username: types.StringValue(userName), RegistryId: types.StringValue(registryID),
		Id: types.StringValue(registryID + "/" + userName), CreatedAt: types.StringUnknown(), LastLoginAt: types.StringUnknown(),
		Managed: types.BoolUnknown(), UpdatedAt: types.StringUnknown(),
	}
	// update runs Update with prior state, and a config that carries the write-only password.
	// The plan has no password, as the framework sends it.
	update := func(t *testing.T, prior, cfg containerregistry.ContainerRegistryUserModel) (tfsdk.State, []string) {
		t.Helper()
		plan := cfg
		plan.PasswordWo = types.StringNull()
		ur := resource.UpdateResponse{State: userState(ctx, t, &prior)}
		r.Update(ctx, resource.UpdateRequest{Config: tfsdk.Config{Schema: sch, Raw: userState(ctx, t, &cfg).Raw}, Plan: tfsdk.Plan{Schema: sch, Raw: userState(ctx, t, &plan).Raw}, State: userState(ctx, t, &prior)}, &ur)
		if ur.Diagnostics.HasError() {
			t.Fatal(ur.Diagnostics)
		}
		f.mu.Lock()
		calls := f.calls
		f.calls = nil
		f.mu.Unlock()
		return ur.State, calls
	}
	prior := base
	prior.PasswordWo = types.StringNull()
	prior.PasswordWoVersion = types.Int64Value(1)

	same := base
	same.PasswordWo = types.StringValue("same-password-1")
	same.PasswordWoVersion = types.Int64Value(1)
	if _, calls := update(t, prior, same); len(calls) != 0 {
		t.Fatalf("an unchanged user sent calls: %q", calls)
	}

	rotated := base
	rotated.PasswordWo = types.StringValue("new-password-2")
	rotated.PasswordWoVersion = types.Int64Value(2)
	st, calls := update(t, prior, rotated)
	var sent []string
	for _, c := range calls {
		if strings.Contains(c, "/password ") {
			sent = append(sent, c)
		}
	}
	if len(sent) != 1 || len(calls) != 1 || !strings.Contains(sent[0], "new-password-2") {
		t.Fatalf("a version-only change must send only the password call: %q", calls)
	}
	if strings.Contains(st.Raw.String(), "new-password-2") {
		t.Fatal("the new password is in the state after rotation")
	}
}
