package containerregistry

import (
	"context"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

type (
	ContainerRegistryModel            = registryModel
	ContainerRegistryUserModel        = userModel
	ContainerRegistryWebhookModel     = webhookModel
	ContainerRegistryCredentialsModel = credentialsModel
)

var (
	ContainerRegistryUserSchema        = userSchema
	ContainerRegistryWebhookSchema     = webhookSchema
	ContainerRegistryCredentialsSchema = credentialsSchema
)

func BuildUpdateContainerRegistryRequest(ctx context.Context, plan, state *registryModel, diags *diag.Diagnostics) v9.ModifyContainerRegistryJSONRequestBody {
	body, _ := buildModifyRequest(ctx, plan, state, diags)
	return body
}
