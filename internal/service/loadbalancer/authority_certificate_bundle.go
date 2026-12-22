package loadbalancer

import (
	"context"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &authorityCertificateBundleResource{}
	_ resource.ResourceWithConfigure   = &authorityCertificateBundleResource{}
	_ resource.ResourceWithImportState = &authorityCertificateBundleResource{}
)

func NewAuthorityCertificateBundleResource() resource.Resource {
	return &authorityCertificateBundleResource{certificateBundleBase{kind: "authority"}}
}

type authorityCertificateBundleResource struct {
	certificateBundleBase
}

func (r *authorityCertificateBundleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_loadbalancer_authority_certificate_bundle"
}

type authorityCertificateBundleModel struct {
	certificateBundleCommonModel

	Certificate types.String `tfsdk:"certificate"`
}

func (r *authorityCertificateBundleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := certificateBundleCommonAttributes("authority")
	attributes["certificate"] = schema.StringAttribute{
		MarkdownDescription: "Certificate authority (CA) certificate as base64 encoded string. Must be in PEM format. Can be used in backend TLS configuration to verify the certificates of the backend members against a private CA.",
		Required:            true,
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "This resource represents authority certificate bundle. Authority certificate bundles contain CA certificates that are used to verify the certificates presented by the backend members.",
		Attributes:          attributes,
	}
}

func setAuthorityCertificateBundleValues(ctx context.Context, data *authorityCertificateBundleModel, bundle *v9.LoadBalancerCertificateBundle, verify bool) diag.Diagnostics {
	var diags diag.Diagnostics

	diags.Append(setCertificateBundleCommonValues(ctx, &data.certificateBundleCommonModel, bundle)...)
	diags.Append(setCertificateValue("certificate", &data.Certificate, bundle.Certificate, verify)...)

	return diags
}

func (r *authorityCertificateBundleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data authorityCertificateBundleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	labels, diags := certificateBundleLabels(ctx, data.Labels)
	resp.Diagnostics.Append(diags...)

	apiReq := v9.CreateLoadBalancerCertificateBundleJSONRequestBody{
		Certificate: utils.ValueStringOrNullable(data.Certificate),
		Name:        data.Name.ValueString(),
		Type:        v9.LoadBalancerCertificateBundleCreateTypeAuthority,
		Labels:      &labels,
	}

	bundle, diags := r.create(ctx, apiReq)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(bundle.Uuid.String())

	resp.Diagnostics.Append(setAuthorityCertificateBundleValues(ctx, &data, bundle, true)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *authorityCertificateBundleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	readCertificateBundle(ctx, &r.certificateBundleBase, req, resp, func(m *authorityCertificateBundleModel) types.String { return m.ID }, setAuthorityCertificateBundleValues)
}

func (r *authorityCertificateBundleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data authorityCertificateBundleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	labels, diags := certificateBundleLabels(ctx, data.Labels)
	resp.Diagnostics.Append(diags...)

	var apiReq v9.ModifyLoadBalancerCertificateBundleJSONRequestBody
	err := apiReq.FromLoadBalancerCertificateBundleAuthorityModify(
		v9.LoadBalancerCertificateBundleAuthorityModify{
			Certificate: utils.ValueStringOrNil(data.Certificate),
			Labels:      &labels,
			Name:        utils.ValueStringOrNil(data.Name),
		},
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create API request for loadbalancer authority certificate bundle modification",
			utils.ErrorDiagnosticDetail(err),
		)
		return
	}

	bundle, diags := r.modify(ctx, data.ID, apiReq)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(setAuthorityCertificateBundleValues(ctx, &data, bundle, true)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
