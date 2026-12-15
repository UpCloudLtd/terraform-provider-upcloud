package containerregistrytests

import (
	"crypto/rand"
	"testing"

	upc "github.com/UpCloudLtd/terraform-provider-upcloud/upcloud"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const (
	accOps   = "upcloud_container_registry_user.ops"
	accAllow = "upcloud_container_registry_ip_allowlist_entry.docs"
)

// TestAccContainerRegistryLifecycle checks the plain attributes against the live API:
//   - create sets every resource as configured
//   - one apply updates the registry, the user and the webhook in place, and keeps the allowlist entry
//   - import of each resource reads back the state
//   - the destroyed registry answers 404 at once
//
//nolint:paralleltest // resource.ParallelTest calls t.Parallel.
func TestAccContainerRegistryLifecycle(t *testing.T) {
	env := accSetup(t)
	vars := env.vars(config.Variables{
		"password": config.StringVariable(rand.Text()),
		"secret":   config.StringVariable(rand.Text()),
	})
	attr := resource.TestCheckResourceAttr
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: upc.TestAccProviderFactories,
		CheckDestroy:             checkRegistryGone,
		Steps: []resource.TestStep{
			{
				ConfigFile:      config.StaticFile("testdata/container_registry_lifecycle_s1.tf"),
				ConfigVariables: vars,
				Check: resource.ComposeAggregateTestCheckFunc(
					attr(accRegistry, "anonymous_pulls_allowed", "false"),
					attr(accRegistry, "labels.env", "tf-acc-test"),
					resource.TestCheckResourceAttrSet(accRegistry, "registry_url"),
					attr(accOps, "permissions.#", "2"),
					attr(accOps, "display_name", "Ops bot"),
					attr(accOps, "email", "ops-bot@example.com"),
					attr(accHook, "url", "https://example.com/tf-acc-test/one"),
					attr(accHook, "headers.X-Env", "one"),
					attr(accAllow, "cidr", "192.0.2.0/24"),
					resource.TestCheckResourceAttrSet(accAllow, "uuid"),
				),
			},
			{
				ConfigFile:      config.StaticFile("testdata/container_registry_lifecycle_s2.tf"),
				ConfigVariables: vars,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(accRegistry, plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction(accOps, plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction(accHook, plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction(accAllow, plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					attr(accRegistry, "anonymous_pulls_allowed", "true"),
					attr(accRegistry, "labels.step", "update"),
					attr(accOps, "permissions.#", "3"),
					resource.TestCheckTypeSetElemAttr(accOps, "permissions.*", "delete"),
					attr(accOps, "display_name", "Ops bot two"),
					attr(accHook, "url", "https://example.com/tf-acc-test/two"),
					attr(accHook, "headers.%", "2"),
					attr(accHook, "headers.X-Env", "two"),
				),
			},
			importRegistry(vars),
			importStep(accOps, vars, "password_wo_version"),
			importStep(accHook, vars, "secret_wo_version"),
			importStep(accAllow, vars),
		},
	})
}
