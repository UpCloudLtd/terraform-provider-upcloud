package containerregistry_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

	upc "github.com/UpCloudLtd/terraform-provider-upcloud/upcloud"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Secrets of the Terraform test. None of them may appear in a plan or a state.
const (
	tfPassword1  = "first-password-1"
	tfPassword2  = "second-password-2"
	tfHookSecret = "hook-secret-1"
	tfHookNew    = "hook-secret-2"
	tfAdminPass  = "upadmin-password-9"
)

var fakeSecrets = noSecret{tfPassword1, tfPassword2, tfHookSecret, tfHookNew, tfAdminPass} //nolint:gochecknoglobals // a fixed list of test values

// fakeRegistry is an in-memory container registry API for the Terraform test. It records the
// password and secret of each write.
type fakeRegistry struct {
	mu       sync.Mutex
	users    map[string]map[string]any
	webhooks map[string]map[string]any
	sent     []string // "<call> <secret>" for each create and password change, "wait" for each registry GET
	patches  int
}

func (f *fakeRegistry) handler() http.Handler {
	const base = "/1.3/container-registry/{uuid}"
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(v); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}
	user := func(u map[string]any) map[string]any {
		return map[string]any{
			"username": u["username"], "permissions": u["permissions"], "active": true, "managed": false,
			"service_uuid": registryID, "created_at": "2026-01-01T00:00:00Z",
			"updated_at": cmp.Or(u["updated_at"], any("2026-01-01T00:00:00Z")),
		}
	}
	webhook := func(h map[string]any) map[string]any {
		return map[string]any{
			"name": h["name"], "url": h["url"], "headers": map[string]string{}, "created_by": "upadmin",
			"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
		}
	}
	decode := func(r *http.Request) map[string]any {
		var b map[string]any
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &b)
		return b
	}
	handle := func(pattern string, fn func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			defer f.mu.Unlock()
			fn(w, r)
		})
	}
	handle("GET /1.3/account", serveAccount)
	handle("POST "+base+"/users", func(w http.ResponseWriter, r *http.Request) {
		b := decode(r)
		name, _ := b["username"].(string)
		f.users[name] = b
		f.sent = append(f.sent, fmt.Sprintf("create-user %s", b["password"]))
		reply(w, http.StatusCreated, user(b))
	})
	handle("GET "+base+"/users/{name}", func(w http.ResponseWriter, r *http.Request) {
		u, ok := f.users[r.PathValue("name")]
		if !ok {
			reply(w, http.StatusNotFound, map[string]any{})
			return
		}
		reply(w, http.StatusOK, user(u))
	})
	handle("PATCH "+base+"/users/{name}", func(w http.ResponseWriter, r *http.Request) {
		f.patches++
		reply(w, http.StatusOK, user(f.users[r.PathValue("name")]))
	})
	handle("POST "+base+"/users/{name}/password", func(w http.ResponseWriter, r *http.Request) {
		f.sent = append(f.sent, fmt.Sprintf("password %s", decode(r)["new_password"]))
		// The live API moves updated_at on a password change.
		if u, ok := f.users[r.PathValue("name")]; ok {
			u["updated_at"] = "2026-01-02T00:00:00Z"
		}
		w.WriteHeader(http.StatusNoContent)
	})
	handle("DELETE "+base+"/users/{name}", func(w http.ResponseWriter, r *http.Request) {
		delete(f.users, r.PathValue("name"))
		w.WriteHeader(http.StatusNoContent)
	})
	handle("POST "+base+"/webhooks", func(w http.ResponseWriter, r *http.Request) {
		b := decode(r)
		name, _ := b["name"].(string)
		f.webhooks[name] = b
		f.sent = append(f.sent, fmt.Sprintf("create-webhook %s", b["secret"]))
		reply(w, http.StatusCreated, webhook(b))
	})
	handle("GET "+base+"/webhooks", func(w http.ResponseWriter, _ *http.Request) {
		list := make([]any, 0, len(f.webhooks))
		for _, h := range f.webhooks {
			list = append(list, webhook(h))
		}
		reply(w, http.StatusOK, map[string]any{"webhooks": list})
	})
	handle("DELETE "+base+"/webhooks/{name}", func(w http.ResponseWriter, r *http.Request) {
		delete(f.webhooks, r.PathValue("name"))
		w.WriteHeader(http.StatusNoContent)
	})
	// Only the registryRunning wait of a user or webhook change reads the registry.
	handle("GET "+base, func(w http.ResponseWriter, _ *http.Request) {
		f.sent = append(f.sent, "wait")
		reply(w, http.StatusOK, map[string]any{"uuid": registryID, "operational_state": "running"})
	})
	handle("GET "+base+"/credentials", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]any{
			"username": "upadmin", "password": tfAdminPass, "registry_url": "registry.example.com",
			"docker_login_command": "docker login registry.example.com -u upadmin",
		})
	})
	return mux
}

// expectSent returns a check of the recorded writes since the last check, in any order.
// It also fails on a user PATCH: no step changes a plain user field.
func (f *fakeRegistry) expectSent(want ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		got := slices.Sorted(slices.Values(f.sent))
		f.sent = nil
		if !slices.Equal(got, slices.Sorted(slices.Values(want))) || f.patches != 0 {
			return fmt.Errorf("sent %q and %d user PATCH calls, want %q and none", got, f.patches, want)
		}
		return nil
	}
}

// noSecret fails when a plan or state JSON holds one of its secrets.
type noSecret []string

func (n *noSecret) check(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	for _, s := range *n {
		if strings.Contains(string(b), s) {
			return fmt.Errorf("found secret %q", s)
		}
	}
	return nil
}

func (n *noSecret) CheckState(_ context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	resp.Error = n.check(req.State)
}

// CheckPlan skips the configuration part of the plan: it holds the literal HCL values, as the
// .tf files do. The planned values, the changes and the prior state must not.
func (n *noSecret) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	p := *req.Plan
	p.Config = nil
	resp.Error = n.check(p)
}

func registryHCL(password string, passwordVersion int, secret string, secretVersion int) string {
	return fmt.Sprintf(`
provider "upcloud" {
  username = "test"
  password = "test"
}

ephemeral "upcloud_container_registry_credentials" "admin" {
  registry_id = %[1]q
}

resource "upcloud_container_registry_user" "deploy" {
  registry_id         = %[1]q
  username            = "deploy-bot"
  permissions         = ["read"]
  password_wo         = %[2]q
  password_wo_version = %[3]d
}

# The ephemeral password feeds a write-only argument, so it never enters the state.
resource "upcloud_container_registry_user" "mirror" {
  registry_id         = %[1]q
  username            = "mirror-bot"
  permissions         = ["read"]
  password_wo         = ephemeral.upcloud_container_registry_credentials.admin.password
  password_wo_version = 1
}

resource "upcloud_container_registry_webhook" "hook" {
  registry_id       = %[1]q
  name              = "hook-1"
  url               = "https://example.com/hook"
  secret_wo         = %[4]q
  secret_wo_version = %[5]d
}
`, registryID, password, passwordVersion, secret, secretVersion)
}

// TestTerraformContainerRegistrySecrets runs the Terraform CLI against a fake API. It checks
// that no secret enters a plan or a state, that a password version change rotates in place,
// and that a secret version change replaces the webhook. It needs terraform 1.11 or later on PATH.
// It is not parallel: t.Setenv points the provider at the fake API.
func TestTerraformContainerRegistrySecrets(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("terraform is not on PATH")
	}
	f := &fakeRegistry{users: map[string]map[string]any{}, webhooks: map[string]map[string]any{}}
	ts := httptest.NewServer(f.handler())
	t.Cleanup(ts.Close)
	t.Setenv(upcloud.EnvDebugAPIBaseURL, ts.URL)
	const deploy, hook = "upcloud_container_registry_user.deploy", "upcloud_container_registry_webhook.hook"
	plans := func(checks ...plancheck.PlanCheck) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{
			PreApply:             append([]plancheck.PlanCheck{&fakeSecrets}, checks...),
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: upc.TestAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            registryHCL(tfPassword1, 1, tfHookSecret, 1),
				ConfigPlanChecks:  plans(),
				ConfigStateChecks: []statecheck.StateCheck{&fakeSecrets},
				Check:             f.expectSent("create-user "+tfPassword1, "create-user "+tfAdminPass, "create-webhook "+tfHookSecret, "wait", "wait", "wait"),
			},
			{
				// A new version sends the password in place.
				Config:            registryHCL(tfPassword2, 2, tfHookSecret, 1),
				ConfigPlanChecks:  plans(plancheck.ExpectResourceAction(deploy, plancheck.ResourceActionUpdate)),
				ConfigStateChecks: []statecheck.StateCheck{&fakeSecrets},
				Check:             f.expectSent("password "+tfPassword2, "wait"),
			},
			{
				// A new secret version replaces the webhook.
				Config:            registryHCL(tfPassword2, 2, tfHookNew, 2),
				ConfigPlanChecks:  plans(plancheck.ExpectResourceAction(hook, plancheck.ResourceActionDestroyBeforeCreate)),
				ConfigStateChecks: []statecheck.StateCheck{&fakeSecrets},
				Check:             f.expectSent("create-webhook "+tfHookNew, "wait"),
			},
			{
				// A new password without a new version plans nothing: Terraform cannot see it.
				Config: registryHCL(tfPassword1, 2, tfHookNew, 2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: f.expectSent(),
			},
		},
	})
}

// serveAccount answers the login check of the provider. The provider calls GET /1.3/account
// in Configure, before any registry request.
func serveAccount(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"account":{"username":"test","credits":0}}`)
}
