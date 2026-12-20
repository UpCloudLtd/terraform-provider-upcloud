package loadbalancer

import (
	"context"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                 = &manualCertificateBundleResource{}
	_ resource.ResourceWithConfigure    = &manualCertificateBundleResource{}
	_ resource.ResourceWithImportState  = &manualCertificateBundleResource{}
	_ resource.ResourceWithUpgradeState = &manualCertificateBundleResource{}
)

func NewManualCertificateBundleResource() resource.Resource {
	return &manualCertificateBundleResource{certificateBundleBase{kind: "manual"}}
}

type manualCertificateBundleResource struct {
	certificateBundleBase
}

func (r *manualCertificateBundleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_loadbalancer_manual_certificate_bundle"
}

type manualCertificateBundleModel struct {
	certificateBundleCommonModel

	Certificate   types.String `tfsdk:"certificate"`
	Intermediates types.String `tfsdk:"intermediates"`
	PrivateKey    types.String `tfsdk:"private_key"`
}

func (r *manualCertificateBundleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = manualCertificateBundleSchemaV1()
}

func manualCertificateBundleSchemaV1() schema.Schema {
	s := manualCertificateBundleSchemaV0()
	s.Version = 1
	intermediates, ok := s.Attributes["intermediates"].(schema.StringAttribute)
	if ok {
		intermediates.Default = stringdefault.StaticString("")
		s.Attributes["intermediates"] = intermediates
	}

	return s
}

func manualCertificateBundleSchemaV0() schema.Schema {
	attributes := certificateBundleCommonAttributes("manual")
	attributes["certificate"] = schema.StringAttribute{
		MarkdownDescription: "Certificate as base64 encoded string. Must be in PEM format.",
		Required:            true,
	}
	attributes["intermediates"] = schema.StringAttribute{
		MarkdownDescription: "Intermediate certificates as base64 encoded string. Must be in PEM format.",
		Optional:            true,
		Computed:            true,
	}
	attributes["private_key"] = schema.StringAttribute{
		MarkdownDescription: "Private key as base64 encoded string. Must be in PEM format.",
		Required:            true,
		Sensitive:           true,
	}

	return schema.Schema{
		MarkdownDescription: "This resource represents manual certificate bundle",
		Attributes:          attributes,
		Version:             0,
	}
}

func (r *manualCertificateBundleResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	schemaV0 := manualCertificateBundleSchemaV0()
	return map[int64]resource.StateUpgrader{
		// State upgrade implementation from 0 to 1
		// No need to change the state as the upgrade is only adding a default value to `intermediates`
		0: {
			PriorSchema: &schemaV0,
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				var priorStateData manualCertificateBundleModel
				resp.Diagnostics.Append(req.State.Get(ctx, &priorStateData)...)
				if resp.Diagnostics.HasError() {
					return
				}

				resp.Diagnostics.Append(resp.State.Set(ctx, priorStateData)...)
			},
		},
	}
}

func setManualCertificateBundleValues(ctx context.Context, data *manualCertificateBundleModel, bundle *v9.LoadBalancerCertificateBundle, verify bool) diag.Diagnostics {
	var diags diag.Diagnostics

	diags.Append(setCertificateBundleCommonValues(ctx, &data.certificateBundleCommonModel, bundle)...)
	diags.Append(setCertificateValue("certificate", &data.Certificate, bundle.Certificate, verify)...)
	diags.Append(setCertificateValue("intermediates", &data.Intermediates, bundle.Intermediates, verify)...)

	return diags
}

// emptyStringAsNull converts config value to value compatible with API:
// - "" to null
// - null and unknown to unknown
func emptyStringAsNull(v types.String) types.String {
	if v.IsNull() || v.IsUnknown() {
		return types.StringUnknown()
	}

	if v.ValueString() == "" {
		return types.StringNull()
	}

	return v
}

func (r *manualCertificateBundleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data manualCertificateBundleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	labels, diags := certificateBundleLabels(ctx, data.Labels)
	resp.Diagnostics.Append(diags...)

	apiReq := v9.CreateLoadBalancerCertificateBundleJSONRequestBody{
		Certificate:   utils.ValueStringOrNullable(data.Certificate),
		Intermediates: utils.ValueStringOrNullable(emptyStringAsNull(data.Intermediates)),
		Name:          data.Name.ValueString(),
		PrivateKey:    utils.ValueStringOrNullable(data.PrivateKey),
		Type:          v9.LoadBalancerCertificateBundleCreateTypeManual,
		Labels:        &labels,
	}

	bundle, diags := r.create(ctx, apiReq)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(bundle.Uuid.String())

	resp.Diagnostics.Append(setManualCertificateBundleValues(ctx, &data, bundle, true)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *manualCertificateBundleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	readCertificateBundle(ctx, &r.certificateBundleBase, req, resp, func(m *manualCertificateBundleModel) types.String { return m.ID }, setManualCertificateBundleValues)
}

func (r *manualCertificateBundleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data manualCertificateBundleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	labels, diags := certificateBundleLabels(ctx, data.Labels)
	resp.Diagnostics.Append(diags...)

	var apiReq v9.LoadBalancerCertificateBundleModify
	err := apiReq.FromLoadBalancerCertificateBundleManualModify(
		v9.LoadBalancerCertificateBundleManualModify{
			Certificate:   utils.ValueStringOrNullable(data.Certificate),
			Intermediates: utils.ValueStringOrNullable(emptyStringAsNull(data.Intermediates)),
			Labels:        &labels,
			Name:          utils.ValueStringOrNil(data.Name),
			PrivateKey:    utils.ValueStringOrNullable(data.PrivateKey),
		},
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create loadbalancer manual certificate bundle modify request",
			utils.ErrorDiagnosticDetail(err),
		)
		return
	}

	bundle, diags := r.modify(ctx, data.ID, apiReq)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(setManualCertificateBundleValues(ctx, &data, bundle, true)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
