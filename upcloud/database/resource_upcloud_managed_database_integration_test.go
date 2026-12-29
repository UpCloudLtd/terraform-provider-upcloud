package databasetests

import (
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/UpCloudLtd/terraform-provider-upcloud/upcloud"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccUpcloudManagedDatabaseIntegration(t *testing.T) {
	testDataS1 := utils.ReadTestDataFile(t, "testdata/integration_s1.tf")
	testDataS2 := utils.ReadTestDataFile(t, "testdata/integration_s2.tf")

	endpointName := "upcloud_managed_database_integration_endpoint.metrics"
	integrationName := "upcloud_managed_database_integration.metrics"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { upcloud.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testDataS1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(endpointName, "type", "prometheus"),
					resource.TestCheckResourceAttr(endpointName, "prometheus_properties.basic_auth_username", "scraper"),
					resource.TestCheckResourceAttr(endpointName, "prometheus_properties.basic_auth_password", "Scraper-password-1"),
					resource.TestCheckResourceAttr(integrationName, "type", "prometheus"),
					resource.TestCheckResourceAttrPair(integrationName, "destination_uuid", endpointName, "id"),
				),
			},
			{
				Config: testDataS2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(endpointName, "prometheus_properties.basic_auth_username", "scraper-2"),
					resource.TestCheckResourceAttr(endpointName, "prometheus_properties.basic_auth_password", "Scraper-password-2"),
				),
			},
			{
				Config:            testDataS2,
				ResourceName:      endpointName,
				ImportState:       true,
				ImportStateVerify: true,
				// Secret values might not be returned by the API.
				ImportStateVerifyIgnore: []string{"prometheus_properties.basic_auth_password"},
			},
			{
				Config:            testDataS2,
				ResourceName:      integrationName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
