package iptests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/upcloud"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/request"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/service"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccUpcloudIPAddressPTRRecord(t *testing.T) {
	resourceName := "upcloud_ip_address_ptr_record.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { upcloud.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: upcloud.TestAccProviderFactories,
		CheckDestroy:             testAccCheckFloatingIPAddressDestroy,
		Steps: []resource.TestStep{
			{
				Config: testUpcloudIPAddressPTRRecordConfig("tf-acc-test.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(resourceName, "ip_address", floatingIPResourceName, "ip_address"),
					resource.TestCheckResourceAttr(resourceName, "ptr_record", "tf-acc-test.example.com"),
				),
			},
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "ip_address",
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[resourceName].Primary.Attributes["ip_address"], nil
				},
			},
			{
				Config: testUpcloudIPAddressPTRRecordConfig("tf-acc-test-updated.example.com"),
				Check:  resource.TestCheckResourceAttr(resourceName, "ptr_record", "tf-acc-test-updated.example.com"),
			},
			{
				Config: testUpcloudIPAddressPTRRecordConfig(""),
				Check:  testAccCheckDefaultPTRRecord(floatingIPResourceName),
			},
		},
	})
}

func testAccCheckDefaultPTRRecord(floatingIPResourceName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		floatingIP, ok := s.RootModule().Resources[floatingIPResourceName]
		if !ok {
			return fmt.Errorf("floating IP resource %s not found", floatingIPResourceName)
		}

		client := upcloud.TestAccProvider.Meta().(*service.Service)
		address, err := client.GetIPAddressDetails(context.Background(), &request.GetIPAddressDetailsRequest{
			Address: floatingIP.Primary.ID,
		})
		if err != nil {
			return err
		}

		expected := fmt.Sprintf("%s.%s.upcloud.host", strings.ReplaceAll(address.Address, ".", "-"), zone)
		if address.PTRRecord != expected {
			return fmt.Errorf("expected PTR record %s, got %s", expected, address.PTRRecord)
		}

		return nil
	}
}

func testUpcloudIPAddressPTRRecordConfig(ptrRecord string) string {
	config := testUpcloudFloatingIPAddressBasicConfig("")

	if ptrRecord != "" {
		config += fmt.Sprintf(`
		resource "upcloud_ip_address_ptr_record" "test" {
			ip_address = upcloud_floating_ip_address.test.ip_address
			ptr_record = "%s"
		}
		`, ptrRecord)
	}

	return config
}
