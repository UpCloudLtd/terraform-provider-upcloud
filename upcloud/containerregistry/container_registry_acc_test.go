package containerregistrytests

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	upc "github.com/UpCloudLtd/terraform-provider-upcloud/upcloud"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	accRegistry = "upcloud_container_registry.this"
	accDeploy   = "upcloud_container_registry_user.deploy"
	accHook     = "upcloud_container_registry_webhook.hook"
)

// accEnv is the setup of one acceptance test: a unique name prefix and a region that takes new registries.
type accEnv struct {
	prefix, region, zone, tier string
}

// accSetup skips without TF_ACC and checks the credentials. UPCLOUD_CONTAINER_REGISTRY_REGION picks
// the region, else the first region that takes new registries. UPCLOUD_CONTAINER_REGISTRY_TIER overrides
// the tier starter_beta. The peering test sets pro_beta.
func accSetup(t *testing.T) accEnv {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("set %s to run acceptance tests", resource.EnvTfAcc)
	}
	upc.TestAccPreCheck(t)
	e := accEnv{prefix: "tf-acc-test-cr-" + strings.ToLower(rand.Text()[:4]) + "-", tier: os.Getenv("UPCLOUD_CONTAINER_REGISTRY_TIER")}
	if e.tier == "" {
		e.tier = "starter_beta"
	}
	e.region, e.zone = accRegion(t, os.Getenv("UPCLOUD_CONTAINER_REGISTRY_REGION"))
	return e
}

// vars returns the variables prefix, region and tier of every testdata file, plus extra.
func (e accEnv) vars(extra config.Variables) config.Variables {
	v := config.Variables{
		"prefix": config.StringVariable(e.prefix),
		"region": config.StringVariable(e.region),
		"tier":   config.StringVariable(e.tier),
	}
	maps.Copy(v, extra)
	return v
}

// importStep imports addr with the config of the prior step and checks it against the state.
// It needs the variables again: plugin-testing writes only the variables of the import step.
func importStep(addr string, vars config.Variables, ignore ...string) resource.TestStep {
	return resource.TestStep{
		ConfigVariables: vars, ResourceName: addr, ImportState: true,
		ImportStateVerify: true, ImportStateVerifyIgnore: ignore,
	}
}

// importRegistry imports the registry. A user or webhook change restarts the registry after its
// own apply, so operational_state and updated_at can move before the import reads them.
func importRegistry(vars config.Variables) resource.TestStep {
	return importStep(accRegistry, vars, "operational_state", "updated_at")
}

// checkRegistryGone checks that a GET of the destroyed registry answers 404 at once.
func checkRegistryGone(s *terraform.State) error {
	rs, ok := s.RootModule().Resources[accRegistry]
	if !ok {
		return nil
	}
	c, err := upcloud.NewFromEnv()
	if err != nil {
		return fmt.Errorf("client: %w", err)
	}
	id, err := uuid.Parse(rs.Primary.ID)
	if err != nil {
		return fmt.Errorf("registry id: %w", err)
	}
	resp, err := c.GetContainerRegistryWithResponse(context.Background(), id)
	if err != nil {
		return fmt.Errorf("get registry: %w", err)
	}
	if resp.StatusCode() != http.StatusNotFound {
		return fmt.Errorf("registry %s after destroy: HTTP %d %s", id, resp.StatusCode(), resp.Body)
	}
	return nil
}

// accRegion returns the region with the name want and its primary zone. An empty want picks the first
// region that takes new registries.
func accRegion(t *testing.T, want string) (name, zone string) {
	t.Helper()
	c, err := upcloud.NewFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.ListContainerRegistryRegionsWithResponse(t.Context())
	if err != nil {
		t.Fatalf("list container registry regions: %v", err)
	}
	if resp.JSON200 == nil {
		t.Fatalf("list container registry regions: %s", resp.Body)
	}
	for _, r := range resp.JSON200.Regions {
		if r.Name == want || (want == "" && r.AllowNew) {
			return r.Name, r.PrimaryZone
		}
	}
	t.Fatalf("no container registry region %q that allows new registries", want)
	return "", ""
}

// registryStatus logs user in to the registry API v2 as docker login does, and returns the HTTP status.
// A 401 with a Bearer challenge asks the token realm, with the same basic auth.
func registryStatus(ctx context.Context, registryURL, user, password string) (int, error) {
	if !strings.Contains(registryURL, "://") {
		registryURL = "https://" + registryURL
	}
	get := func(u string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, fmt.Errorf("request %s: %w", u, err)
		}
		req.SetBasicAuth(user, password)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("get %s: %w", u, err)
		}
		_ = resp.Body.Close()
		return resp, nil
	}
	resp, err := get(strings.TrimSuffix(registryURL, "/") + "/v2/")
	if err != nil {
		return 0, err
	}
	challenge := resp.Header.Get("WWW-Authenticate")
	if resp.StatusCode != http.StatusUnauthorized || !strings.HasPrefix(challenge, "Bearer ") {
		return resp.StatusCode, nil
	}
	params := map[string]string{}
	for _, m := range regexp.MustCompile(`(\w+)="([^"]*)"`).FindAllStringSubmatch(challenge, -1) {
		params[m[1]] = m[2]
	}
	q := url.Values{"service": {params["service"]}, "account": {user}}
	resp, err = get(params["realm"] + "?" + q.Encode())
	if err != nil {
		return 0, err
	}
	return resp.StatusCode, nil
}

// expectLogin waits up to two minutes until the login of user gives the HTTP status want.
// The password getter runs at check time, so it may read the API.
func expectLogin(user string, password func() (string, error), want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		registryURL := s.RootModule().Resources[accRegistry].Primary.Attributes["registry_url"]
		pw, err := password()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var got int
		for ctx.Err() == nil {
			if got, err = registryStatus(ctx, registryURL, user, pw); err == nil && got == want {
				return nil
			}
			time.Sleep(5 * time.Second)
		}
		return fmt.Errorf("login %s to %s: got HTTP %d, want %d: %w", user, registryURL, got, want, err)
	}
}

func fixed(s string) func() (string, error) { return func() (string, error) { return s, nil } }

// adminPassword reads the registry credentials from the API, as the ephemeral resource does.
func adminPassword(s *terraform.State) func() (string, error) {
	return func() (string, error) {
		c, err := upcloud.NewFromEnv()
		if err != nil {
			return "", fmt.Errorf("client: %w", err)
		}
		id, err := uuid.Parse(s.RootModule().Resources[accRegistry].Primary.ID)
		if err != nil {
			return "", fmt.Errorf("registry id: %w", err)
		}
		resp, err := c.GetContainerRegistryCredentialsWithResponse(context.Background(), id)
		if err != nil || resp.JSON200 == nil {
			return "", fmt.Errorf("get credentials: %w", err)
		}
		return resp.JSON200.Password, nil
	}
}

// TestAccContainerRegistrySecrets checks the write-only secrets against the live API:
//   - create sends the passwords, and the users can log in to the registry
//   - a password version change rotates in place: the new password works and the old one fails
//   - the ephemeral admin password feeds a write-only password
//   - a secret version change replaces the webhook under the same name
//   - import reads the user back without drift
//
// No plan or state holds a password or a secret. Import leaves password_wo_version null,
// a known limit, so the import step ignores it.
//
//nolint:paralleltest // resource.ParallelTest calls t.Parallel.
func TestAccContainerRegistrySecrets(t *testing.T) {
	env := accSetup(t)
	pw1, pw2 := rand.Text(), rand.Text()
	hook1, hook2 := rand.Text(), rand.Text()
	secrets := noSecret{pw1, pw2, hook1, hook2}
	file := config.StaticFile("testdata/container_registry_secrets.tf")
	vars := func(pw string, pwv int, hook string, hookv int) config.Variables {
		return env.vars(config.Variables{
			"password": config.StringVariable(pw), "password_version": config.IntegerVariable(pwv),
			"secret": config.StringVariable(hook), "secret_version": config.IntegerVariable(hookv),
		})
	}
	plans := func(checks ...plancheck.PlanCheck) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: append([]plancheck.PlanCheck{&secrets}, checks...)}
	}
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: upc.TestAccProviderFactories,
		CheckDestroy:             checkRegistryGone,
		Steps: []resource.TestStep{
			{
				ConfigFile:        file,
				ConfigVariables:   vars(pw1, 1, hook1, 1),
				ConfigPlanChecks:  plans(),
				ConfigStateChecks: []statecheck.StateCheck{&secrets},
				Check: resource.ComposeAggregateTestCheckFunc(
					expectLogin("deploy-bot", fixed(pw1), http.StatusOK),
					func(s *terraform.State) error {
						// Later steps also check that no plan or state holds the admin password.
						pw, err := adminPassword(s)()
						if err != nil {
							return err
						}
						secrets = append(secrets, pw)
						return expectLogin("mirror-bot", fixed(pw), http.StatusOK)(s)
					},
				),
			},
			{
				ConfigFile:        file,
				ConfigVariables:   vars(pw2, 2, hook1, 1),
				ConfigPlanChecks:  plans(plancheck.ExpectResourceAction(accDeploy, plancheck.ResourceActionUpdate)),
				ConfigStateChecks: []statecheck.StateCheck{&secrets},
				Check: resource.ComposeAggregateTestCheckFunc(
					expectLogin("deploy-bot", fixed(pw2), http.StatusOK),
					expectLogin("deploy-bot", fixed(pw1), http.StatusUnauthorized),
				),
			},
			{
				ConfigFile:        file,
				ConfigVariables:   vars(pw2, 2, hook2, 2),
				ConfigPlanChecks:  plans(plancheck.ExpectResourceAction(accHook, plancheck.ResourceActionDestroyBeforeCreate)),
				ConfigStateChecks: []statecheck.StateCheck{&secrets},
			},
			importStep(accDeploy, vars(pw2, 2, hook2, 2), "password_wo_version"),
		},
	})
}
