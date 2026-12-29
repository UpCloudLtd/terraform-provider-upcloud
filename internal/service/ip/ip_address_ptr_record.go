package ip

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	validatorutil "github.com/UpCloudLtd/terraform-provider-upcloud/internal/validator"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/request"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/service"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var (
	_ resource.Resource                = &ipAddressPTRRecordResource{}
	_ resource.ResourceWithConfigure   = &ipAddressPTRRecordResource{}
	_ resource.ResourceWithImportState = &ipAddressPTRRecordResource{}
)

func NewIPAddressPTRRecordResource() resource.Resource {
	return &ipAddressPTRRecordResource{}
}

type ipAddressPTRRecordResource struct {
	client *service.Service
}

func (r *ipAddressPTRRecordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ip_address_ptr_record"
}

// Configure adds the provider configured client to the resource.
func (r *ipAddressPTRRecordResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetClientFromProviderData(req.ProviderData)
}

type ipAddressPTRRecordModel struct {
	ID        types.String `tfsdk:"id"`
	IPAddress types.String `tfsdk:"ip_address"`
	PTRRecord types.String `tfsdk:"ptr_record"`
}

func (r *ipAddressPTRRecordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the reverse DNS (PTR) record of a public IP address. " +
			"Destroying the resource restores the default PTR record of the address.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Identifier of the resource. Contains the same value as `ip_address`.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"ip_address": schema.StringAttribute{
				MarkdownDescription: "Public IPv4 or IPv6 address to set the PTR record for.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validatorutil.NewFrameworkStringValidator(validation.IsIPAddress),
				},
			},
			"ptr_record": schema.StringAttribute{
				MarkdownDescription: "A fully qualified domain name.",
				Required:            true,
				Validators: []validator.String{
					// The API client detaches the IP address if all modified values are empty.
					stringvalidator.LengthAtLeast(1),
				},
			},
		},
	}
}

func (r *ipAddressPTRRecordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ipAddressPTRRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	ip, err := r.modifyPTRRecord(ctx, data.IPAddress.ValueString(), data.PTRRecord.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to set PTR record of IP address",
			utils.ErrorDiagnosticDetail(err),
		)
		return
	}

	data.ID = data.IPAddress
	data.PTRRecord = types.StringValue(ip.PTRRecord)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ipAddressPTRRecordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ipAddressPTRRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	ip, err := r.client.GetIPAddressDetails(ctx, &request.GetIPAddressDetailsRequest{
		Address: data.ID.ValueString(),
	})
	if err != nil {
		if utils.IsNotFoundError(err) {
			resp.State.RemoveResource(ctx)
		} else {
			resp.Diagnostics.AddError(
				"Unable to read IP address details",
				utils.ErrorDiagnosticDetail(err),
			)
		}
		return
	}

	// Only set on import, to not replace the configured notation of an IPv6 address.
	if data.IPAddress.IsNull() {
		data.IPAddress = data.ID
	}
	data.PTRRecord = types.StringValue(ip.PTRRecord)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ipAddressPTRRecordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data ipAddressPTRRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	ip, err := r.modifyPTRRecord(ctx, data.ID.ValueString(), data.PTRRecord.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to modify PTR record of IP address",
			utils.ErrorDiagnosticDetail(err),
		)
		return
	}

	data.PTRRecord = types.StringValue(ip.PTRRecord)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ipAddressPTRRecordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ipAddressPTRRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.restoreDefaultPTRRecord(ctx, data.ID.ValueString())
	// There is nothing to restore if the IP address has already been released.
	if err != nil && !utils.IsNotFoundError(err) {
		resp.Diagnostics.AddError(
			"Unable to restore default PTR record of IP address",
			utils.ErrorDiagnosticDetail(err),
		)
	}
}

func (r *ipAddressPTRRecordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *ipAddressPTRRecordResource) modifyPTRRecord(ctx context.Context, address, ptrRecord string) (*upcloud.IPAddress, error) {
	return utils.RetryOnServerStateIllegal(ctx, func(ctx context.Context) (*upcloud.IPAddress, error) {
		return r.client.ModifyIPAddress(ctx, &request.ModifyIPAddressRequest{
			IPAddress: address,
			PTRRecord: ptrRecord,
		})
	})
}

func (r *ipAddressPTRRecordResource) restoreDefaultPTRRecord(ctx context.Context, address string) error {
	ip, err := r.client.GetIPAddressDetails(ctx, &request.GetIPAddressDetailsRequest{
		Address: address,
	})
	if err != nil {
		return err
	}

	ptrRecord, err := defaultPTRRecord(ip.Address, ip.Zone)
	if err != nil {
		return err
	}

	_, err = r.modifyPTRRecord(ctx, address, ptrRecord)
	return err
}

// defaultPTRRecord returns the PTR record that UpCloud sets for new public IP addresses. For example,
// `185-70-197-194.pl-waw1.upcloud.host` for IPv4 and `e0a4-b3ff-fe19-512f.v6.pl-waw1.upcloud.host`
// for IPv6, where only the interface identifier (last 64 bits) of the address is included.
func defaultPTRRecord(address, zone string) (string, error) {
	addr, err := netip.ParseAddr(address)
	if err != nil {
		return "", fmt.Errorf("failed to determine default PTR record: %w", err)
	}

	if zone == "" {
		return "", errors.New("failed to determine default PTR record: zone of the IP address is unknown")
	}

	if addr.Is4() {
		return fmt.Sprintf("%s.%s.upcloud.host", strings.ReplaceAll(addr.String(), ".", "-"), zone), nil
	}

	b := addr.As16()
	return fmt.Sprintf("%x-%x-%x-%x.v6.%s.upcloud.host", b[8:10], b[10:12], b[12:14], b[14:16], zone), nil
}
