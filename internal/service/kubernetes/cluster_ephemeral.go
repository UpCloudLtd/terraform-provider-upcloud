package kubernetes

import (
	"context"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"

	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/request"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/service"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
)

func NewKubernetesClusterEphemeral() ephemeral.EphemeralResource {
	return &kubernetesClusterEphemeral{}
}

var (
	_ ephemeral.EphemeralResource              = &kubernetesClusterEphemeral{}
	_ ephemeral.EphemeralResourceWithConfigure = &kubernetesClusterEphemeral{}
)

type kubernetesClusterEphemeral struct {
	client *service.Service
}

func (e *kubernetesClusterEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_cluster"
}

func (e *kubernetesClusterEphemeral) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.client, resp.Diagnostics = utils.GetClientFromProviderData(req.ProviderData)
}

func (e *kubernetesClusterEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	deprecationMessage := "The `upcloud_kubernetes_cluster` ephemeral resource is deprecated. Use the `upcloud_kubernetes_kubeconfig` ephemeral resource instead and set the cluster UUID to its `cluster` attribute."

	resp.Schema = schema.Schema{
		DeprecationMessage: deprecationMessage,
		MarkdownDescription: utils.DescriptionWithDeprecationWarning(
			deprecationMessage,
			"Managed Kubernetes cluster details. Please refer to [Terraform documentation on sensitive data](https://www.terraform.io/language/state/sensitive-data) to keep the credential data as safe as possible.",
		),
		Attributes: map[string]schema.Attribute{
			"client_certificate": schema.StringAttribute{
				Description: clientCertificateDescription,
				Computed:    true,
			},
			"client_key": schema.StringAttribute{
				Description: clientKeyDescription,
				Computed:    true,
				Sensitive:   true,
			},
			"cluster_ca_certificate": schema.StringAttribute{
				Description: clusterCACertificateDescription,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Required:    true,
				Description: idDescription,
			},
			"host": schema.StringAttribute{
				Computed:    true,
				Description: hostDescription,
			},
			"kubeconfig": schema.StringAttribute{
				Description: kubeconfigDescription,
				Computed:    true,
				Sensitive:   true,
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: nameDescription,
			},
		},
	}
}

func (e *kubernetesClusterEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var data kubernetesClusterDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	clusterID := data.ID.ValueString()

	s, err := e.client.GetKubernetesKubeconfig(ctx, &request.GetKubernetesKubeconfigRequest{
		UUID: clusterID,
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to read cluster kubeconfig",
			utils.ErrorDiagnosticDetail(err),
		)
		return
	}

	resp.Diagnostics.Append(data.setKubeconfigData(s)...)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &data)...)
}
