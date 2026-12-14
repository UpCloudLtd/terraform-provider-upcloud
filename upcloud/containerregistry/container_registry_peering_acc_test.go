package containerregistrytests

import (
	"crypto/rand"
	"fmt"
	"testing"

	upc "github.com/UpCloudLtd/terraform-provider-upcloud/upcloud"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const accPeering = "upcloud_container_registry_network_peering.this"

// TestAccContainerRegistryNetworkPeering peers a registry with a private network in the primary zone
// of its region, after rejecting a public registry, and moves access mode through dual and private:
//   - public mode is rejected before the peering request; dual mode creates an active peering
//     with a private hostname. The API may leave out gateway_network_uuid.
//   - each access mode change updates the registry in place and keeps the peering
//   - import of the registry and the peering reads back the state
//   - the destroyed registry answers 404 at once; the peering goes before the registry
//
//nolint:paralleltest // resource.ParallelTest calls t.Parallel.
func TestAccContainerRegistryNetworkPeering(t *testing.T) {
	env := accSetup(t)
	env.tier = "pro_beta" // starter_beta answers HTTP 403: no SDN network peering on that tier.
	octet := make([]byte, 1)
	_, _ = rand.Read(octet)
	cidr := fmt.Sprintf("172.16.%d.0/24", octet[0]%250)
	file := config.StaticFile("testdata/container_registry_peering.tf")
	vars := func(mode string) config.Variables {
		return env.vars(config.Variables{
			"zone":        config.StringVariable(env.zone),
			"cidr":        config.StringVariable(cidr),
			"access_mode": config.StringVariable(mode),
		})
	}
	modeStep := func(mode string) resource.TestStep {
		return resource.TestStep{
			ConfigFile:      file,
			ConfigVariables: vars(mode),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(accRegistry, plancheck.ResourceActionUpdate),
				plancheck.ExpectResourceAction(accPeering, plancheck.ResourceActionNoop),
			}},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(accRegistry, "access_mode", mode),
				resource.TestCheckResourceAttr(accPeering, "status", "active"),
			),
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: upc.TestAccProviderFactories,
		CheckDestroy:             checkRegistryGone,
		Steps: []resource.TestStep{
			{
				ConfigFile:      file,
				ConfigVariables: vars("public"),
				ExpectError:     upc.IgnoreWhitespaceDiff(`access_mode "public"; set it to "dual" or "private"`),
			},
			{
				ConfigFile:      file,
				ConfigVariables: vars("dual"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(accRegistry, "access_mode", "dual"),
					resource.TestCheckResourceAttr(accPeering, "status", "active"),
					resource.TestCheckResourceAttr(accPeering, "network_cidr", cidr),
					resource.TestCheckResourceAttr(accPeering, "zone", env.zone),
					resource.TestCheckResourceAttrPair(accPeering, "network_uuid", "upcloud_network.this", "id"),
					resource.TestCheckResourceAttrSet(accPeering, "private_hostname"),
				),
			},
			importStep(accPeering, vars("dual")),
			modeStep("dual"),
			modeStep("private"),
			importRegistry(vars("private")),
			// Back to public, so the destroy does not remove the only way in first.
			modeStep("public"),
		},
	})
}
