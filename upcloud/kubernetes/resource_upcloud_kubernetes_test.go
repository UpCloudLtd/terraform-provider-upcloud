package kubernetestests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/UpCloudLtd/terraform-provider-upcloud/upcloud"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/request"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"golang.org/x/mod/semver"
)

// getLatestVersions fetches the latest Kubernetes versions from the UpCloud API
// and returns the two most recent versions as strings.
func getLatestVersions(t *testing.T) (string, string) {
	t.Helper()

	client := utils.NewServiceWithCredentialsFromEnv(t)
	versions, err := client.GetKubernetesVersions(context.Background(), &request.GetKubernetesVersionsRequest{})
	if err != nil {
		return "", ""
	}

	var v []string
	for _, version := range versions {
		v = append(v, version.Id)
	}
	semver.Sort(v)

	n := len(v)
	if n < 2 {
		return v[0], v[0]
	}
	return v[n-2], v[n-1]
}

func hasSuffix(suffix string) resource.CheckResourceAttrWithFunc {
	return func(value string) error {
		if strings.HasSuffix(value, suffix) {
			return nil
		}
		return fmt.Errorf("expected value to have suffix %q, got: %s", suffix, value)
	}
}

func contains(substr string) resource.CheckResourceAttrWithFunc {
	return func(value string) error {
		if strings.Contains(value, substr) {
			return nil
		}
		return fmt.Errorf("expected value to contain %q", substr)
	}
}

func hasPrefix(prefix string) resource.CheckResourceAttrWithFunc {
	return func(value string) error {
		if strings.HasPrefix(value, prefix) {
			return nil
		}
		return fmt.Errorf("expected value to have prefix %q, got: %s", prefix, value)
	}
}

func TestAccUpcloudKubernetes(t *testing.T) {
	testDataS1 := utils.ReadTestDataFile(t, "testdata/kubernetes_s1.tf")
	testDataS2 := utils.ReadTestDataFile(t, "testdata/kubernetes_s2.tf")

	cName := "upcloud_kubernetes_cluster.main"
	dsName := "data.upcloud_kubernetes_cluster.main"
	g1Name := "upcloud_kubernetes_node_group.g1"
	g2Name := "upcloud_kubernetes_node_group.g2"
	g3Name := "upcloud_kubernetes_node_group.g3"
	g4Name := "upcloud_kubernetes_node_group.g4"
	g5Name := "upcloud_kubernetes_node_group.g5"
	g6Name := "upcloud_kubernetes_node_group.g6"
	g7Name := "upcloud_kubernetes_node_group.g7"

	s1Version, s2Version := getLatestVersions(t)

	variables := func(version string) map[string]config.Variable {
		return map[string]config.Variable{
			"ver": config.StringVariable(version),
		}
	}

	verifyImportStep := func(name string, ignore ...string) resource.TestStep {
		return resource.TestStep{
			Config:                  testDataS1,
			ConfigVariables:         variables(s1Version),
			ResourceName:            name,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: ignore,
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { upcloud.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:          testDataS1,
				ConfigVariables: variables(s1Version),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemAttr(cName, "control_plane_ip_filter.*", "0.0.0.0/0"),
					resource.TestCheckResourceAttr(cName, "name", "tf-acc-test-k8s-cluster"),
					resource.TestCheckResourceAttr(cName, "version", s1Version),
					resource.TestCheckResourceAttr(cName, "zone", "fi-hel2"),
					resource.TestCheckResourceAttr(cName, "storage_encryption", "none"),
					resource.TestCheckResourceAttrSet(cName, "network_cidr"),
					resource.TestCheckResourceAttrSet(cName, "plan"),
					resource.TestCheckResourceAttr(cName, "fetch_kubeconfig", "false"),
					resource.TestCheckNoResourceAttr(cName, "kubeconfig.%"),
					resource.TestCheckNoResourceAttr(cName, "kubeconfig.host"),
					resource.TestCheckResourceAttr(g1Name, "name_prefix", "small"),
					resource.TestCheckResourceAttrWith(g1Name, "name", hasPrefix("small-")),
					resource.TestCheckResourceAttr(g2Name, "name", "medium"),
					resource.TestCheckResourceAttr(g1Name, "anti_affinity", "true"),
					resource.TestCheckResourceAttr(g2Name, "anti_affinity", "false"),
					resource.TestCheckResourceAttr(g1Name, "node_count", "2"),
					resource.TestCheckResourceAttr(g2Name, "node_count", "1"),
					resource.TestCheckResourceAttr(g1Name, "ssh_keys.#", "1"),
					resource.TestCheckResourceAttr(g2Name, "ssh_keys.#", "1"),
					resource.TestCheckResourceAttr(g1Name, "labels.%", "2"),
					resource.TestCheckResourceAttr(g2Name, "labels.%", "3"),
					resource.TestCheckResourceAttr(g1Name, "labels.env", "dev"),
					resource.TestCheckResourceAttr(g1Name, "labels.managedBy", "tf"),
					resource.TestCheckTypeSetElemAttr(g1Name, "ssh_keys.*", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIO3fnjc8UrsYDNU8365mL3lnOPQJg18V42Lt8U/8Sm+r testt_test"),
					resource.TestCheckTypeSetElemNestedAttrs(g1Name, "kubelet_args.*", map[string]string{
						"key":   "log-flush-frequency",
						"value": "5s",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(g1Name, "taint.*", map[string]string{
						"effect": "NoExecute",
						"key":    "taintKey",
						"value":  "taintValue",
					}),
					resource.TestCheckResourceAttr(g1Name, "utility_network_access", "true"),
					resource.TestCheckResourceAttr(g2Name, "utility_network_access", "false"),
					resource.TestCheckResourceAttr(g1Name, "node_updates.#", "0"),
					resource.TestCheckResourceAttr(g2Name, "node_updates.#", "1"),
					resource.TestCheckResourceAttr(g2Name, "node_updates.0.kubernetes_patches", "false"),
					resource.TestCheckResourceAttr(g2Name, "node_updates.0.schedule_dow", "daily"),
					resource.TestCheckResourceAttr(g2Name, "node_updates.0.schedule_time", "06:00"),
					resource.TestCheckResourceAttr(g3Name, "name", "encrypted-custom"),
					resource.TestCheckResourceAttr(g3Name, "plan", "custom"),
					resource.TestCheckResourceAttr(g3Name, "storage_encryption", "data-at-rest"),
					resource.TestCheckResourceAttr(g3Name, "custom_plan.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(g3Name, "custom_plan.*", map[string]string{
						"cores":        "1",
						"memory":       "2048",
						"storage_size": "25",
						"storage_tier": "maxiops",
					}),
					resource.TestCheckResourceAttrWith(g5Name, "name", hasPrefix("updates-modify-")),
					resource.TestCheckResourceAttr(g5Name, "node_updates.0.kubernetes_patches", "false"),
					resource.TestCheckResourceAttr(g5Name, "node_updates.0.schedule_dow", "Monday"),
					resource.TestCheckResourceAttr(g5Name, "node_updates.0.schedule_time", "03:00"),
					resource.TestCheckResourceAttr(g6Name, "node_updates.#", "0"),
					resource.TestCheckResourceAttr(g7Name, "node_updates.#", "1"),
				),
			},
			{
				// Refresh state to include node-groups in the state.
				Config:          testDataS1,
				ConfigVariables: variables(s1Version),
			},
			verifyImportStep(cName, "state"),
			verifyImportStep(g1Name),
			verifyImportStep(g2Name),
			verifyImportStep(g3Name),
			{
				Config: testDataS2,
				// Test cluster upgrade
				ConfigVariables: variables(s2Version),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(cName, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(g1Name, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(g2Name, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(g3Name, plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction(g4Name, plancheck.ResourceActionCreate),
						plancheck.ExpectResourceAction(g5Name, plancheck.ResourceActionCreateBeforeDestroy),
						plancheck.ExpectResourceAction(g6Name, plancheck.ResourceActionDestroyBeforeCreate),
						plancheck.ExpectResourceAction(g7Name, plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(cName, "control_plane_ip_filter.#", "0"),
					resource.TestCheckResourceAttr(cName, "version", s2Version),
					resource.TestCheckResourceAttr(cName, "fetch_kubeconfig", "true"),
					resource.TestCheckResourceAttrPair(cName, "kubeconfig.host", dsName, "host"),
					resource.TestCheckResourceAttrPair(cName, "kubeconfig.kubeconfig", dsName, "kubeconfig"),
					resource.TestCheckResourceAttrPair(cName, "kubeconfig.cluster_ca_certificate", dsName, "cluster_ca_certificate"),
					resource.TestCheckResourceAttrPair(cName, "kubeconfig.client_certificate", dsName, "client_certificate"),
					resource.TestCheckResourceAttrPair(cName, "kubeconfig.client_key", dsName, "client_key"),
					resource.TestCheckResourceAttr(g1Name, "node_count", "1"),
					resource.TestCheckResourceAttr(g2Name, "node_count", "2"),

					// Cloud Native plan node group checks
					resource.TestCheckResourceAttr(g4Name, "name", "cn-50g-storage"),
					resource.TestCheckResourceAttr(g4Name, "plan", "CLOUDNATIVE-4xCPU-8GB"),
					resource.TestCheckResourceAttr(g4Name, "node_count", "1"),
					resource.TestCheckResourceAttr(g4Name, "cloud_native_plan.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(g4Name, "cloud_native_plan.*", map[string]string{
						"storage_size": "50",
						"storage_tier": "standard",
					}),

					// Replaced node groups have the new node_updates configuration
					resource.TestCheckResourceAttrWith(g5Name, "name", hasPrefix("updates-modify-")),
					resource.TestCheckResourceAttr(g5Name, "node_updates.0.kubernetes_patches", "true"),
					resource.TestCheckResourceAttr(g5Name, "node_updates.0.schedule_dow", "Sunday"),
					resource.TestCheckResourceAttr(g5Name, "node_updates.0.schedule_time", "04:30"),
					resource.TestCheckResourceAttr(g6Name, "node_updates.#", "1"),
					resource.TestCheckResourceAttr(g6Name, "node_updates.0.schedule_dow", "Saturday"),
					resource.TestCheckResourceAttr(g6Name, "node_updates.0.schedule_time", "12:00"),
					resource.TestCheckResourceAttr(g7Name, "node_updates.#", "0"),
				),
			},
		},
	})
}

func TestAccUpcloudKubernetes_labels(t *testing.T) {
	testDataS1 := utils.ReadTestDataFile(t, "testdata/kubernetes_labels_s1.tf")
	testDataS2 := utils.ReadTestDataFile(t, "testdata/kubernetes_labels_s2.tf")
	testDataS3 := utils.ReadTestDataFile(t, "testdata/kubernetes_labels_s3.tf")

	cluster := "upcloud_kubernetes_cluster.main"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { upcloud.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testDataS1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemAttr(cluster, "control_plane_ip_filter.*", "0.0.0.0/0"),
					resource.TestCheckResourceAttr(cluster, "name", "tf-acc-test-k8s-labels-cluster"),
					resource.TestCheckResourceAttr(cluster, "zone", "pl-waw1"),
					resource.TestCheckResourceAttr(cluster, "labels.%", "1"),
					resource.TestCheckResourceAttr(cluster, "labels.test", "terraform-provider-acceptance-test"),
					resource.TestCheckResourceAttr(cluster, "storage_encryption", "data-at-rest"),
				),
			},
			{
				Config: testDataS2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(cluster, "name", "tf-acc-test-k8s-labels-cluster"),
					resource.TestCheckResourceAttr(cluster, "labels.%", "2"),
					resource.TestCheckResourceAttr(cluster, "labels.test", "terraform-provider-acceptance-test"),
					resource.TestCheckResourceAttr(cluster, "labels.managed-by", "terraform"),
				),
			},
			{
				Config: testDataS3,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(cluster, "name", "tf-acc-test-k8s-labels-cluster"),
					resource.TestCheckResourceAttr(cluster, "labels.%", "0"),
				),
			},
		},
	})
}

func TestAccUpcloudKubernetes_authentication(t *testing.T) {
	testDataS1 := utils.ReadTestDataFile(t, "testdata/kubernetes_authentication_s1.tf")
	testDataS2 := utils.ReadTestDataFile(t, "testdata/kubernetes_authentication_s2.tf")

	auth := "upcloud_kubernetes_cluster_authentication.main"
	clusterKubeconfig := "data.upcloud_kubernetes_kubeconfig.cluster"
	oidcKubeconfig := "data.upcloud_kubernetes_kubeconfig.oidc"

	// Cluster level kubeconfig contains client credentials, OIDC kubeconfig does not.
	kubeconfigChecks := func(audience string, oidcID resource.CheckResourceAttrWithFunc) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrPair(clusterKubeconfig, "id", "upcloud_kubernetes_cluster.main", "id"),
			resource.TestCheckResourceAttrSet(clusterKubeconfig, "kubeconfig"),
			resource.TestCheckResourceAttrSet(clusterKubeconfig, "host"),
			resource.TestCheckResourceAttrSet(clusterKubeconfig, "cluster_ca_certificate"),
			resource.TestCheckResourceAttrSet(clusterKubeconfig, "client_certificate"),
			resource.TestCheckResourceAttrSet(clusterKubeconfig, "client_key"),

			resource.TestCheckResourceAttrWith(oidcKubeconfig, "id", oidcID),
			resource.TestCheckResourceAttrWith(oidcKubeconfig, "kubeconfig", contains(audience)),
			resource.TestCheckResourceAttrPair(oidcKubeconfig, "host", clusterKubeconfig, "host"),
			resource.TestCheckResourceAttrPair(oidcKubeconfig, "cluster_ca_certificate", clusterKubeconfig, "cluster_ca_certificate"),
			resource.TestCheckNoResourceAttr(oidcKubeconfig, "client_certificate"),
			resource.TestCheckNoResourceAttr(oidcKubeconfig, "client_key"),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { upcloud.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testDataS1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(auth, "cluster", "upcloud_kubernetes_cluster.main", "id"),
					resource.TestCheckResourceAttr(auth, "name", "example"),
					resource.TestCheckResourceAttr(auth, "issuer_url", "https://accounts.example.com"),
					resource.TestCheckResourceAttr(auth, "audiences.#", "1"),
					resource.TestCheckResourceAttr(auth, "audiences.0", "client-id-123"),
					resource.TestCheckResourceAttr(auth, "claim_mappings.username.claim", "email"),
					resource.TestCheckResourceAttr(auth, "claim_mappings.username.prefix", "oidc:"),
					resource.TestCheckNoResourceAttr(auth, "claim_mappings.groups"),
					// Without audience, the first audience of the issuer is used.
					kubeconfigChecks("client-id-123", hasSuffix("/example")),
				),
			},
			{
				Config: testDataS2,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(auth, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(auth, "audiences.#", "2"),
					resource.TestCheckResourceAttr(auth, "audience_match_policy", "MatchAny"),
					resource.TestCheckResourceAttr(auth, "claim_mappings.username.claim", "email"),
					resource.TestCheckResourceAttr(auth, "claim_mappings.username.prefix", "oidc:"),
					resource.TestCheckResourceAttr(auth, "claim_mappings.groups.prefix", ""),
					resource.TestCheckResourceAttr(auth, "claim_mappings.extra.#", "1"),
					resource.TestCheckResourceAttr(auth, "claim_validation_rules.#", "2"),
					resource.TestCheckResourceAttr(auth, "user_validation_rules.#", "1"),
					kubeconfigChecks("client-id-456", hasSuffix("/example/client-id-456")),
				),
			},
			{
				Config:            testDataS2,
				ResourceName:      auth,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Removing the optional fields clears them
				Config: testDataS1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(auth, "audiences.#", "1"),
					resource.TestCheckNoResourceAttr(auth, "audience_match_policy"),
					resource.TestCheckNoResourceAttr(auth, "claim_mappings.groups"),
					resource.TestCheckNoResourceAttr(auth, "claim_mappings.extra"),
					resource.TestCheckNoResourceAttr(auth, "claim_validation_rules.#"),
					resource.TestCheckNoResourceAttr(auth, "user_validation_rules.#"),
					kubeconfigChecks("client-id-123", hasSuffix("/example")),
				),
			},
		},
	})
}

func expectNoop(addresses ...string) []plancheck.PlanCheck {
	checks := make([]plancheck.PlanCheck, 0, len(addresses))
	for _, address := range addresses {
		checks = append(checks, plancheck.ExpectResourceAction(address, plancheck.ResourceActionNoop))
	}
	return checks
}

func TestAccUpcloudKubernetes_storageEncryption(t *testing.T) {
	testDataS1 := utils.ReadTestDataFile(t, "testdata/kubernetes_storage_encryption_s1.tf")
	testDataS2 := utils.ReadTestDataFile(t, "testdata/kubernetes_storage_encryption_s2.tf")
	clusterDataAtRest := "upcloud_kubernetes_cluster.data-at-rest"
	clusterNone := "upcloud_kubernetes_cluster.none"
	nodeGroupDataAtRest := "upcloud_kubernetes_node_group.data-at-rest"
	nodeGroupNone := "upcloud_kubernetes_node_group.none"
	nodeGroupUnset := "upcloud_kubernetes_node_group.unset"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { upcloud.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testDataS1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeGroupDataAtRest, "storage_encryption", "data-at-rest"),
					resource.TestCheckResourceAttr(nodeGroupNone, "storage_encryption", "none"),
					resource.TestCheckNoResourceAttr(nodeGroupUnset, "storage_encryption"),
				),
			},
			{
				Config:             testDataS1,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeGroupDataAtRest, "storage_encryption", "data-at-rest"),
					resource.TestCheckResourceAttr(nodeGroupNone, "storage_encryption", "none"),
				),
			},
			{
				Config:            testDataS1,
				ResourceName:      nodeGroupDataAtRest,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:            testDataS1,
				ResourceName:      nodeGroupNone,
				ImportState:       true,
				ImportStateVerify: true,
				// API omits node-group storage_encryption when it matches the cluster default/no explicit
				// value is persisted, so import cannot distinguish explicit "none" from an unset value.
				ImportStateVerifyIgnore: []string{"storage_encryption"},
			},
			{
				Config: testDataS2,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: expectNoop(clusterDataAtRest, clusterNone, nodeGroupDataAtRest, nodeGroupNone, nodeGroupUnset),
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeGroupDataAtRest, "storage_encryption", "data-at-rest"),
					resource.TestCheckResourceAttr(nodeGroupNone, "storage_encryption", "none"),
					resource.TestCheckNoResourceAttr(nodeGroupUnset, "storage_encryption"),
				),
			},
			{
				Config:             testDataS2,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeGroupDataAtRest, "storage_encryption", "data-at-rest"),
					resource.TestCheckResourceAttr(nodeGroupNone, "storage_encryption", "none"),
				),
			},
			{
				Config:            testDataS2,
				ResourceName:      nodeGroupDataAtRest,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:            testDataS2,
				ResourceName:      nodeGroupUnset,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccUpcloudKubernetes_storageEncryption_UpgradeFromV5_41_0(t *testing.T) {
	testData := utils.ReadTestDataFile(t, "testdata/kubernetes_storage_encryption_s2.tf")
	clusterDataAtRest := "upcloud_kubernetes_cluster.data-at-rest"
	clusterNone := "upcloud_kubernetes_cluster.none"
	nodeGroupDataAtRest := "upcloud_kubernetes_node_group.data-at-rest"
	nodeGroupNone := "upcloud_kubernetes_node_group.none"
	nodeGroupUnset := "upcloud_kubernetes_node_group.unset"
	// Use unique names and networks to not conflict with other tests running in parallel.
	variables := map[string]config.Variable{
		"basename":                  config.StringVariable("tf-acc-test-k8s-storage-encryption-upgrade-"),
		"network_cidr_data_at_rest": config.StringVariable("172.23.52.0/24"),
		"network_cidr_none":         config.StringVariable("172.23.62.0/24"),
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() { upcloud.TestAccPreCheck(t) },
		Steps: []resource.TestStep{
			{
				ExternalProviders: map[string]resource.ExternalProvider{
					"upcloud": {
						Source:            "upcloudltd/upcloud",
						VersionConstraint: "= 5.41.0",
					},
				},
				Config:          testData,
				ConfigVariables: variables,
			},
			{
				ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
				Config:                   testData,
				ConfigVariables:          variables,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: expectNoop(clusterDataAtRest, clusterNone, nodeGroupDataAtRest, nodeGroupNone, nodeGroupUnset),
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeGroupDataAtRest, "storage_encryption", "data-at-rest"),
					resource.TestCheckNoResourceAttr(nodeGroupNone, "storage_encryption"),
				),
			},
			{
				ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
				Config:                   testData,
				ConfigVariables:          variables,
				ResourceName:             nodeGroupDataAtRest,
				ImportState:              true,
				ImportStateVerify:        true,
			},
			{
				ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
				Config:                   testData,
				ConfigVariables:          variables,
				ResourceName:             nodeGroupNone,
				ImportState:              true,
				ImportStateVerify:        true,
			},
		},
	})
}
