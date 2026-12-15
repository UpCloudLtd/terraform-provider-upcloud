package containerregistry_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"testing"

	upc "github.com/UpCloudLtd/terraform-provider-upcloud/upcloud"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const stopApplyMsg = "plan is valid, apply skipped"

// planTestdata holds the configs of the acceptance tests in upcloud/containerregistry.
const planTestdata = "../../../upcloud/containerregistry/testdata/"

// planVars returns the variables prefix, region and tier of every testdata file, plus extra.
func planVars(extra config.Variables) config.Variables {
	v := config.Variables{
		"prefix": config.StringVariable("tf-acc-test-cr-plan-"),
		"region": config.StringVariable("europe-1"),
		"tier":   config.StringVariable("starter_beta"),
	}
	maps.Copy(v, extra)
	return v
}

// stopApply runs the secret check, and then fails with stopApplyMsg, so the step ends before the apply.
// PlanOnly does not run PreApply checks. A failed secret check keeps its own error.
type stopApply struct{ secrets noSecret }

func (s stopApply) CheckPlan(ctx context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	if s.secrets.CheckPlan(ctx, req, resp); resp.Error == nil {
		resp.Error = errors.New(stopApplyMsg)
	}
}

// TestTerraformTestdataPlans plans each acceptance config with the Terraform CLI, without an API.
// A plan of new resources sends no request, so a mismatch between a testdata file and the schema
// fails here, before a billed acceptance run. It needs terraform on PATH.
// It is not parallel: t.Setenv points the provider at a server that fails every request but the login check.
func TestTerraformTestdataPlans(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("terraform is not on PATH")
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/1.3/account" {
			serveAccount(w, r)
			return
		}
		t.Errorf("plan sent %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(ts.Close)
	t.Setenv(upcloud.EnvDebugAPIBaseURL, ts.URL)
	t.Setenv("UPCLOUD_USERNAME", "test")
	t.Setenv("UPCLOUD_PASSWORD", "test")
	secrets := config.Variables{"password": config.StringVariable("password-1"), "secret": config.StringVariable("secret-1")}
	for _, tc := range []struct { //nolint:paralleltest // t.Setenv in the parent forbids parallel subtests.
		file string
		vars config.Variables
	}{
		{"container_registry_secrets.tf", config.Variables{
			"password": config.StringVariable("password-1"), "password_version": config.IntegerVariable(1),
			"secret": config.StringVariable("secret-1"), "secret_version": config.IntegerVariable(1),
		}},
		{"container_registry_lifecycle_s1.tf", secrets},
		{"container_registry_lifecycle_s2.tf", secrets},
		{"container_registry_peering.tf", config.Variables{
			"zone": config.StringVariable("de-fra1"), "cidr": config.StringVariable("172.16.1.0/24"),
			"access_mode": config.StringVariable("dual"),
		}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: upc.TestAccProviderFactories,
				Steps: []resource.TestStep{{
					ConfigFile:      config.StaticFile(planTestdata + tc.file),
					ConfigVariables: planVars(tc.vars),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
						stopApply{noSecret{"password-1", "secret-1"}},
					}},
					ExpectError: regexp.MustCompile(stopApplyMsg),
				}},
			})
		})
	}
}
