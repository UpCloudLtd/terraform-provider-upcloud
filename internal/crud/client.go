package crud

import (
	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// clientFrom returns the v9 client in the provider data. Managed resources, ephemeral resources
// and data sources share it. It returns false when the data is nil or has another type.
func clientFrom(data any, d *diag.Diagnostics) (Client, bool) {
	c, diags := utils.GetV9ClientFromProviderData(data)
	d.Append(diags...)
	return c, c != nil && !diags.HasError()
}
