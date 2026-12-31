package kubernetes

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	validatorutil "github.com/UpCloudLtd/terraform-provider-upcloud/internal/validator"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource                = &kubernetesNodeGroupResource{}
	_ resource.ResourceWithConfigure   = &kubernetesNodeGroupResource{}
	_ resource.ResourceWithImportState = &kubernetesNodeGroupResource{}
)

var (
	validTaintKeyRegExp = regexp.MustCompile("^[ -^`-~]+[ -~]*$") // Printable ASCII characters: ' ' (Space), ..., '^', '_', '`', ..., `~`
	validScheduleTime   = regexp.MustCompile("^([01][0-9]|2[0-3]):[0-5][0-9]$")
)

const (
	invalidTaintKeyMessage = "must only contain printable ASCII characters and must not start with an underscore"

	nodeGroupPollInterval       = 5 * time.Second
	nodeGroupMaxRetriesOnErrors = 3
)

func NewKubernetesNodeGroupResource() resource.Resource {
	return &kubernetesNodeGroupResource{}
}

type kubernetesNodeGroupResource struct {
	client *v9.ClientWithResponses
}

func (r *kubernetesNodeGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_node_group"
}

// Configure adds the provider configured client to the resource.
func (r *kubernetesNodeGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

type kubernetesNodeGroupModel struct {
	AntiAffinity         types.Bool   `tfsdk:"anti_affinity"`
	Cluster              types.String `tfsdk:"cluster"`
	CustomPlan           types.List   `tfsdk:"custom_plan"`
	GPUPlan              types.List   `tfsdk:"gpu_plan"`
	CloudNativePlan      types.List   `tfsdk:"cloud_native_plan"`
	KubeletArgs          types.Set    `tfsdk:"kubelet_args"`
	ID                   types.String `tfsdk:"id"`
	Labels               types.Map    `tfsdk:"labels"`
	Name                 types.String `tfsdk:"name"`
	NamePrefix           types.String `tfsdk:"name_prefix"`
	NodeCount            types.Int64  `tfsdk:"node_count"`
	NodeUpdates          types.List   `tfsdk:"node_updates"`
	Plan                 types.String `tfsdk:"plan"`
	SSHKeys              types.Set    `tfsdk:"ssh_keys"`
	StorageEncryption    types.String `tfsdk:"storage_encryption"`
	Taint                types.Set    `tfsdk:"taint"`
	UtilityNetworkAccess types.Bool   `tfsdk:"utility_network_access"`
}

type customPlanModel struct {
	Cores       types.Int64  `tfsdk:"cores"`
	Memory      types.Int64  `tfsdk:"memory"`
	StorageSize types.Int64  `tfsdk:"storage_size"`
	StorageTier types.String `tfsdk:"storage_tier"`
}

type gpuPlanModel struct {
	StorageSize types.Int64  `tfsdk:"storage_size"`
	StorageTier types.String `tfsdk:"storage_tier"`
}

type cloudNativePlanModel struct {
	StorageSize types.Int64  `tfsdk:"storage_size"`
	StorageTier types.String `tfsdk:"storage_tier"`
}

type nodeUpdatesModel struct {
	KubernetesPatches types.Bool   `tfsdk:"kubernetes_patches"`
	ScheduleDow       types.String `tfsdk:"schedule_dow"`
	ScheduleTime      types.String `tfsdk:"schedule_time"`
}

type kubeletArgModel struct {
	Key   types.String `tfsdk:"key"`
	Value types.String `tfsdk:"value"`
}

type taintModel struct {
	Effect types.String `tfsdk:"effect"`
	Key    types.String `tfsdk:"key"`
	Value  types.String `tfsdk:"value"`
}

func (r *kubernetesNodeGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nameReValidator := stringvalidator.RegexMatches(resourceNameRegexp, fmt.Sprintf("name should only contain lowercase alphanumeric characters and dashes (a-z, 0-9, -). Name should not start or end with a dash. Regular expresion used to check validation: %s", resourceNameRegexp))

	resp.Schema = schema.Schema{
		MarkdownDescription: "This resource represents a node group in a [Managed Kubernetes](https://upcloud.com/products/managed-kubernetes) cluster. The node groups are used to define the worker nodes of the cluster.",
		Attributes: map[string]schema.Attribute{
			"anti_affinity": schema.BoolAttribute{
				MarkdownDescription: "If set to true, nodes in this group will be placed on separate compute hosts. Please note that anti-affinity policy is considered 'best effort' and enabling it does not fully guarantee that the nodes will end up on different hardware.",
				Computed:            true,
				Optional:            true,
				Default:             booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.RequiresReplace(),
				},
			},
			"cluster": schema.StringAttribute{
				MarkdownDescription: idDescription,
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "Computed ID of the node group. This is a combination of the cluster UUID and the node group name, separated with a `/`.",
				Computed:            true,
			},
			"labels": utils.LabelsAttributeWithValidators(
				"node_group",
				[]validator.String{stringvalidator.RegexMatches(utils.ValidLabelKeyRegExp, utils.InvalidLabelKeyMessage)},
				[]validator.String{stringvalidator.LengthBetween(0, 255)},
				mapplanmodifier.RequiresReplace(),
			),
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the node group. Needs to be unique within a cluster. Either `name` or `name_prefix` must be specified.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtMost(resourceNameMaxLength),
					nameReValidator,
					stringvalidator.ExactlyOneOf(
						path.MatchRoot("name_prefix"),
					),
				},
			},
			"name_prefix": schema.StringAttribute{
				MarkdownDescription: "Like name, but appends a random string to the end to create a unique name beginning with the specified prefix. This enables using `create_before_destroy` lifecycle setting. Conflicts with `name`.",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtMost(resourceNameMaxLength - 6), // 6 characters are reserved for the random suffix
					nameReValidator,
				},
			},
			"node_count": schema.Int64Attribute{
				MarkdownDescription: "Amount of nodes to provision in the node group.",
				Required:            true,
				Validators: []validator.Int64{
					int64validator.Between(0, math.MaxInt32),
				},
			},
			"plan": schema.StringAttribute{
				MarkdownDescription: "The server plan used for the node group. You can list available plans with `upctl server plans`",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"ssh_keys": schema.SetAttribute{
				MarkdownDescription: "You can optionally select SSH keys to be added as authorized keys to the nodes in this node group. This allows you to connect to the nodes via SSH once they are running.",
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				Default: setdefault.StaticValue(
					types.SetValueMust(
						types.StringType,
						[]attr.Value{},
					),
				),
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.RequiresReplace(),
				},
			},
			"storage_encryption": schema.StringAttribute{
				MarkdownDescription: "The storage encryption strategy to use for the nodes in this group. If not set, the cluster's storage encryption strategy is used. If the cluster's storage encryption strategy is not set either, the storage is not encrypted. Valid values are `data-at-rest` and `none`.",
				Computed:            true,
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(v9.KubernetesStorageEncryptionDataAtRest),
						string(v9.KubernetesStorageEncryptionNone),
					),
				},
			},
			"utility_network_access": schema.BoolAttribute{
				MarkdownDescription: "If set to false, nodes in this group will not have access to utility network.",
				Computed:            true,
				Optional:            true,
				Default:             booldefault.StaticBool(true),
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.RequiresReplace(),
				},
			},
		},
		Blocks: map[string]schema.Block{
			"node_updates": schema.ListNestedBlock{
				MarkdownDescription: "Schedule for periodic package updates on the nodes of this group. Changing this block replaces the node group.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.RequiresReplace(),
				},
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"kubernetes_patches": schema.BoolAttribute{
							MarkdownDescription: "If set to true, updates include Kubernetes package patch updates (kubeadm, kubectl, kubelet).",
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(false),
							PlanModifiers: []planmodifier.Bool{
								boolplanmodifier.RequiresReplace(),
							},
						},
						"schedule_dow": schema.StringAttribute{
							MarkdownDescription: "The day of the week on which updates are performed. Valid values are `Monday`, `Tuesday`, `Wednesday`, `Thursday`, `Friday`, `Saturday`, `Sunday`, and `daily`.",
							Required:            true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.RequiresReplace(),
							},
							Validators: []validator.String{
								stringvalidator.OneOf(
									string(v9.KubernetesNodeUpdatesScheduleDowMonday),
									string(v9.KubernetesNodeUpdatesScheduleDowTuesday),
									string(v9.KubernetesNodeUpdatesScheduleDowWednesday),
									string(v9.KubernetesNodeUpdatesScheduleDowThursday),
									string(v9.KubernetesNodeUpdatesScheduleDowFriday),
									string(v9.KubernetesNodeUpdatesScheduleDowSaturday),
									string(v9.KubernetesNodeUpdatesScheduleDowSunday),
									string(v9.KubernetesNodeUpdatesScheduleDowDaily),
								),
							},
						},
						"schedule_time": schema.StringAttribute{
							MarkdownDescription: "The time at which updates are applied, in UTC and `HH:MM` format, e.g. `06:00`.",
							Required:            true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.RequiresReplace(),
							},
							Validators: []validator.String{
								stringvalidator.RegexMatches(validScheduleTime, "must be a time in HH:MM format"),
							},
						},
					},
				},
			},
			"custom_plan": schema.ListNestedBlock{
				MarkdownDescription: "Resource properties for custom plan. This block is required for `custom` plans only.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.RequiresReplace(),
					getCustomPlanPlanModifier(),
				},
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"cores": schema.Int64Attribute{
							MarkdownDescription: "The number of CPU cores dedicated to individual node group nodes.",
							Required:            true,
							PlanModifiers: []planmodifier.Int64{
								int64planmodifier.RequiresReplace(),
							},
							Validators: []validator.Int64{
								int64validator.Between(1, 20),
							},
						},
						"memory": schema.Int64Attribute{
							MarkdownDescription: "The amount of memory in megabytes to assign to individual node group node. Value needs to be divisible by 1024.",
							Required:            true,
							PlanModifiers: []planmodifier.Int64{
								int64planmodifier.RequiresReplace(),
							},
							Validators: []validator.Int64{
								int64validator.Between(2048, 131072),
								validatorutil.DivisibleBy(1024),
							},
						},
						"storage_size": schema.Int64Attribute{
							MarkdownDescription: "The size of the storage device in gigabytes.",
							Required:            true,
							PlanModifiers: []planmodifier.Int64{
								int64planmodifier.RequiresReplace(),
							},
							Validators: []validator.Int64{
								int64validator.Between(1, 4096),
							},
						},
						"storage_tier": schema.StringAttribute{
							MarkdownDescription: "The storage tier to use.",
							Optional:            true,
							Computed:            true,
							Default:             stringdefault.StaticString(string(v9.KubernetesStorageTierMaxiops)),
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.RequiresReplace(),
							},
							Validators: []validator.String{
								stringvalidator.OneOf(
									string(v9.KubernetesStorageTierMaxiops),
									string(v9.KubernetesStorageTierHdd),
									string(v9.KubernetesStorageTierStandard),
								),
							},
						},
					},
				},
			},
			"gpu_plan": schema.ListNestedBlock{
				MarkdownDescription: "Resource properties for GPU plan storage configuration. This block is optional for GPU plans.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.RequiresReplace(),
					getGPUPlanPlanModifier(),
				},
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"storage_size": schema.Int64Attribute{
							MarkdownDescription: "The size of the storage device in gigabytes.",
							Optional:            true,
							PlanModifiers: []planmodifier.Int64{
								int64planmodifier.RequiresReplace(),
							},
							Validators: []validator.Int64{
								int64validator.Between(1, 4096),
							},
						},
						"storage_tier": schema.StringAttribute{
							MarkdownDescription: "The storage tier to use.",
							Optional:            true,
							Computed:            true,
							Default:             stringdefault.StaticString(string(v9.KubernetesStorageTierMaxiops)),
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.RequiresReplace(),
							},
							Validators: []validator.String{
								stringvalidator.OneOf(
									string(v9.KubernetesStorageTierMaxiops),
									string(v9.KubernetesStorageTierHdd),
									string(v9.KubernetesStorageTierStandard),
								),
							},
						},
					},
				},
			},
			"cloud_native_plan": schema.ListNestedBlock{
				MarkdownDescription: "Resource properties for Cloud Native plan storage configuration. This block is optional for Cloud Native plans.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.RequiresReplace(),
					getCloudNativePlanPlanModifier(),
				},
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"storage_size": schema.Int64Attribute{
							MarkdownDescription: "The size of the storage device in gigabytes.",
							Optional:            true,
							PlanModifiers: []planmodifier.Int64{
								int64planmodifier.RequiresReplace(),
							},
							Validators: []validator.Int64{
								int64validator.Between(1, 4096),
							},
						},
						"storage_tier": schema.StringAttribute{
							MarkdownDescription: "The storage tier to use.",
							Optional:            true,
							Computed:            true,
							Default:             stringdefault.StaticString(string(v9.KubernetesStorageTierMaxiops)),
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.RequiresReplace(),
							},
							Validators: []validator.String{
								stringvalidator.OneOf(
									string(v9.KubernetesStorageTierMaxiops),
									string(v9.KubernetesStorageTierHdd),
									string(v9.KubernetesStorageTierStandard),
								),
							},
						},
					},
				},
			},
			"kubelet_args": schema.SetNestedBlock{
				MarkdownDescription: `Additional arguments for kubelet for the nodes in this group. Configure the arguments without leading ` + "`" + `--` + "`" + `. The API will prefix the arguments with ` + "`" + `--` + "`" + ` when preparing kubelet call.

    Note that these arguments will be passed directly to kubelet CLI on each worker node without any validation. Passing invalid arguments can break your whole cluster. Be extra careful when adding kubelet args.`,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.RequiresReplace(),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"key": schema.StringAttribute{
							MarkdownDescription: "Kubelet argument key.",
							Required:            true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.RequiresReplace(),
							},
							Validators: []validator.String{
								stringvalidator.RegexMatches(regexp.MustCompile("^[a-zA-Z0-9-]+$"), "needs to match regexp ^[a-zA-Z0-9-]+$"),
							},
						},
						"value": schema.StringAttribute{
							MarkdownDescription: "Kubelet argument value.",
							Required:            true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.RequiresReplace(),
							},
							Validators: []validator.String{
								stringvalidator.LengthBetween(0, 255),
							},
						},
					},
				},
			},
			"taint": schema.SetNestedBlock{
				MarkdownDescription: "Taints for the nodes in this group.",
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.RequiresReplace(),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"effect": schema.StringAttribute{
							MarkdownDescription: "Taint effect.",
							Required:            true,
							Validators: []validator.String{
								stringvalidator.OneOf(
									string(v9.KubernetesEffectNoExecute),
									string(v9.KubernetesEffectNoSchedule),
									string(v9.KubernetesEffectPreferNoSchedule),
								),
							},
						},
						"key": schema.StringAttribute{
							MarkdownDescription: "Taint key.",
							Required:            true,
							Validators: []validator.String{
								stringvalidator.RegexMatches(validTaintKeyRegExp, invalidTaintKeyMessage),
							},
						},
						"value": schema.StringAttribute{
							MarkdownDescription: "Taint value.",
							Required:            true,
							Validators: []validator.String{
								stringvalidator.LengthBetween(0, 255),
							},
						},
					},
				},
			},
		},
	}
}

func (r *kubernetesNodeGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data kubernetesNodeGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	var labels map[string]string
	if !data.Labels.IsNull() && !data.Labels.IsUnknown() {
		resp.Diagnostics.Append(data.Labels.ElementsAs(ctx, &labels, false)...)
	}

	var sshKeys []string
	if !data.SSHKeys.IsNull() && !data.SSHKeys.IsUnknown() {
		resp.Diagnostics.Append(data.SSHKeys.ElementsAs(ctx, &sshKeys, false)...)
	}

	// Build the appropriate plan based on plan type
	var customPlan *v9.KubernetesNodeGroupCustomPlan
	var gpuPlan *v9.KubernetesNodeGroupGPUPlan
	var cloudNativePlan *v9.KubernetesNodeGroupCloudNativePlan
	var diags diag.Diagnostics

	planType := data.Plan.ValueString()
	if planType == "custom" {
		customPlan, diags = buildCustomPlan(ctx, data.CustomPlan)
		resp.Diagnostics.Append(diags...)
	} else if strings.HasPrefix(planType, gpuPlanPrefix) {
		gpuPlan, diags = buildGPUPlan(ctx, data.GPUPlan)
		resp.Diagnostics.Append(diags...)
	} else if strings.HasPrefix(planType, cloudNativePlanPrefix) {
		cloudNativePlan, diags = buildCloudNativePlan(ctx, data.CloudNativePlan)
		resp.Diagnostics.Append(diags...)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	kubeletArgs, diags := buildKubeletArgs(ctx, data.KubeletArgs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	taints, diags := buildTaints(ctx, data.Taint)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	nodeUpdates, diags := buildNodeUpdates(ctx, data.NodeUpdates)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	clusterUUID, diags := parseClusterUUID(data.Cluster.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	if name == "" && !data.NamePrefix.IsNull() {
		name = utils.WithRandomSuffix(data.NamePrefix.ValueString())
		data.Name = types.StringValue(name)
	}

	apiReq := v9.CreateKubernetesClusterNodeGroupJSONRequestBody{
		Count: int32(data.NodeCount.ValueInt64()),
		Labels: nonEmptyPointer(utils.LabelsMapToSliceFn(labels, func(k, v string) v9.KubernetesLabel {
			return v9.KubernetesLabel{Key: k, Value: &v}
		})),
		Name:                 name,
		Plan:                 data.Plan.ValueString(),
		SshKeys:              nonEmptyPointer(sshKeys),
		KubeletArgs:          nonEmptyPointer(kubeletArgs),
		Taints:               nonEmptyPointer(taints),
		AntiAffinity:         data.AntiAffinity.ValueBoolPointer(),
		UtilityNetworkAccess: data.UtilityNetworkAccess.ValueBoolPointer(),
		CustomPlan:           customPlan,
		GpuPlan:              gpuPlan,
		CloudNativePlan:      cloudNativePlan,
		NodeUpdates:          nodeUpdates,
	}
	if encryption := data.StorageEncryption.ValueString(); encryption != "" {
		storageEncryption := v9.KubernetesStorageEncryption(encryption)
		apiReq.StorageEncryption = &storageEncryption
	}

	apiResp, err := r.client.CreateKubernetesClusterNodeGroupWithResponse(ctx, clusterUUID, apiReq)
	if err != nil {
		resp.Diagnostics.Append(kubernetesError("Unable to create Kubernetes node group", err)...)
		return
	}

	// The API responds with 200, while its schema declares 201.
	if status := apiResp.StatusCode(); status != http.StatusOK && status != http.StatusCreated {
		resp.Diagnostics.Append(kubernetesStatusError("Unable to create Kubernetes node group", apiResp.Status(), apiResp.Body)...)
		return
	}

	data.ID = types.StringValue(utils.MarshalID(data.Cluster.ValueString(), name))

	ng, diags := waitForNodeGroupRunning(ctx, r.client, clusterUUID, name)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(setNodeGroupValues(ctx, &data, ng)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *kubernetesNodeGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data kubernetesNodeGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if data.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)

		return
	}

	var cluster, name string
	err := utils.UnmarshalID(data.ID.ValueString(), &cluster, &name)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to unmarshal Kubernetes node group name",
			utils.ErrorDiagnosticDetail(err),
		)

		return
	}

	clusterUUID, diags := parseClusterUUID(cluster)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := r.client.GetKubernetesClusterNodeGroupWithResponse(ctx, clusterUUID, name)
	if err != nil {
		resp.Diagnostics.Append(kubernetesError("Unable to read Kubernetes node group details", err)...)
		return
	}

	if apiResp.StatusCode() == http.StatusNotFound {
		resp.State.RemoveResource(ctx)
		return
	}

	if apiResp.StatusCode() != http.StatusOK || apiResp.JSON200 == nil {
		resp.Diagnostics.Append(kubernetesStatusError("Unable to read Kubernetes node group details", apiResp.Status(), apiResp.Body)...)
		return
	}

	resp.Diagnostics.Append(setNodeGroupValues(ctx, &data, apiResp.JSON200)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *kubernetesNodeGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data kubernetesNodeGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	var nodeCountState types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("node_count"), &nodeCountState)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Compare node count attribute value between plan and prior state
	if data.NodeCount.Equal(nodeCountState) {
		return
	}

	clusterUUID, diags := parseClusterUUID(data.Cluster.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	count := int32(data.NodeCount.ValueInt64())

	apiResp, err := r.client.ModifyKubernetesClusterNodeGroupWithResponse(ctx, clusterUUID, name, v9.ModifyKubernetesClusterNodeGroupJSONRequestBody{
		Count: &count,
	})
	if err != nil {
		resp.Diagnostics.Append(kubernetesError("Unable to modify Kubernetes node group", err)...)
		return
	}

	if apiResp.StatusCode() >= http.StatusMultipleChoices {
		resp.Diagnostics.Append(kubernetesStatusError("Unable to modify Kubernetes node group", apiResp.Status(), apiResp.Body)...)
		return
	}

	data.ID = types.StringValue(utils.MarshalID(data.Cluster.ValueString(), name))

	ng, diags := waitForNodeGroupRunning(ctx, r.client, clusterUUID, name)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(setNodeGroupValues(ctx, &data, ng)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *kubernetesNodeGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data kubernetesNodeGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	clusterUUID, diags := parseClusterUUID(data.Cluster.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()

	// The body of a successful response is not used, so avoid failing on parsing it.
	apiResp, err := r.client.DeleteKubernetesClusterNodeGroup(ctx, clusterUUID, name)
	if err != nil {
		resp.Diagnostics.Append(kubernetesError("Unable to delete Kubernetes node group", err)...)
	} else {
		defer apiResp.Body.Close()
		if apiResp.StatusCode >= http.StatusMultipleChoices {
			body, _ := io.ReadAll(apiResp.Body)
			resp.Diagnostics.Append(kubernetesStatusError("Unable to delete Kubernetes node group", apiResp.Status, body)...)
		}
	}

	// wait before continuing so that all nodes are destroyed
	resp.Diagnostics.Append(waitForNodeGroupToBeDeleted(ctx, r.client, clusterUUID, name)...)
}

func (r *kubernetesNodeGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setNodeGroupValues(ctx context.Context, data *kubernetesNodeGroupModel, ng *v9.KubernetesNodeGroupDetails) diag.Diagnostics {
	var diags, respDiagnostics diag.Diagnostics

	isImport := data.Cluster.ValueString() == ""

	var cluster, name string
	err := utils.UnmarshalID(data.ID.ValueString(), &cluster, &name)
	if err != nil {
		respDiagnostics.AddError(
			"Unable to unmarshal Kubernetes node group name",
			utils.ErrorDiagnosticDetail(err),
		)
	}

	data.AntiAffinity = types.BoolValue(utils.ValueOrEmpty(ng.AntiAffinity))
	data.Cluster = types.StringValue(cluster)

	// Handle custom plan
	if isImport || !data.CustomPlan.IsNull() {
		customPlans := make([]customPlanModel, 0)
		if ng.CustomPlan != nil {
			customPlans = append(customPlans, customPlanModel{
				Cores:       types.Int64Value(int64(ng.CustomPlan.Cores)),
				Memory:      types.Int64Value(int64(ng.CustomPlan.Memory)),
				StorageSize: types.Int64Value(int64(ng.CustomPlan.StorageSize)),
				StorageTier: types.StringValue(string(utils.ValueOrEmpty(ng.CustomPlan.StorageTier))),
			})
		}
		data.CustomPlan, diags = types.ListValueFrom(ctx, data.CustomPlan.ElementType(ctx), customPlans)
		respDiagnostics.Append(diags...)
	}

	// Handle GPU plan
	if isImport || !data.GPUPlan.IsNull() {
		gpuPlans := make([]gpuPlanModel, 0)
		if ng.GpuPlan != nil {
			gpuPlans = append(gpuPlans, gpuPlanModel{
				StorageSize: types.Int64Value(int64(ng.GpuPlan.StorageSize)),
				StorageTier: types.StringValue(string(utils.ValueOrEmpty(ng.GpuPlan.StorageTier))),
			})
		}
		data.GPUPlan, diags = types.ListValueFrom(ctx, data.GPUPlan.ElementType(ctx), gpuPlans)
		respDiagnostics.Append(diags...)
	}

	// Handle Cloud Native plan
	if isImport || !data.CloudNativePlan.IsNull() {
		cloudNativePlans := make([]cloudNativePlanModel, 0)
		if ng.CloudNativePlan != nil {
			cloudNativePlans = append(cloudNativePlans, cloudNativePlanModel{
				StorageSize: types.Int64Value(int64(ng.CloudNativePlan.StorageSize)),
				StorageTier: types.StringValue(string(utils.ValueOrEmpty(ng.CloudNativePlan.StorageTier))),
			})
		}
		data.CloudNativePlan, diags = types.ListValueFrom(ctx, data.CloudNativePlan.ElementType(ctx), cloudNativePlans)
		respDiagnostics.Append(diags...)
	}

	if isImport || !data.NodeUpdates.IsNull() {
		nodeUpdates := make([]nodeUpdatesModel, 0)
		if ng.NodeUpdates != nil {
			nodeUpdates = append(nodeUpdates, nodeUpdatesModel{
				KubernetesPatches: types.BoolValue(ng.NodeUpdates.KubernetesPatches),
				ScheduleDow:       types.StringValue(string(ng.NodeUpdates.ScheduleDow)),
				ScheduleTime:      types.StringValue(ng.NodeUpdates.ScheduleTime),
			})
		}
		data.NodeUpdates, diags = types.ListValueFrom(ctx, data.NodeUpdates.ElementType(ctx), nodeUpdates)
		respDiagnostics.Append(diags...)
	}

	if isImport || !data.KubeletArgs.IsNull() {
		kubeletArgs := make([]kubeletArgModel, 0)
		for _, arg := range utils.ValueOrEmpty(ng.KubeletArgs) {
			kubeletArgs = append(kubeletArgs, kubeletArgModel{
				Key:   types.StringValue(arg.Key),
				Value: types.StringValue(arg.Value),
			})
		}

		data.KubeletArgs, diags = types.SetValueFrom(ctx, data.KubeletArgs.ElementType(ctx), kubeletArgs)
		respDiagnostics.Append(diags...)
	}

	labels := utils.LabelsSliceToMapFn(utils.ValueOrEmpty(ng.Labels), func(label v9.KubernetesLabel) (string, string) {
		return label.Key, utils.ValueOrEmpty(label.Value)
	})
	data.Labels, diags = types.MapValueFrom(ctx, types.StringType, labels)
	respDiagnostics.Append(diags...)

	data.Name = types.StringValue(ng.Name)

	namePrefixRe := regexp.MustCompile(fmt.Sprintf("^(.*)-[%s]{5}$", utils.RandomSuffixChars))
	namePrefixMatch := namePrefixRe.FindStringSubmatch(ng.Name)
	if isImport && len(namePrefixMatch) > 1 {
		data.NamePrefix = types.StringValue(namePrefixMatch[1])
	}

	data.NodeCount = types.Int64Value(int64(ng.Count))
	data.Plan = types.StringValue(ng.Plan)

	if isImport || !data.SSHKeys.IsNull() {
		data.SSHKeys, diags = types.SetValueFrom(ctx, types.StringType, utils.ValueOrEmpty(ng.SshKeys))
		respDiagnostics.Append(diags...)
	}

	data.StorageEncryption = setNodeGroupStorageEncryption(data.StorageEncryption, ng.StorageEncryption)

	if isImport || !data.Taint.IsNull() {
		taints := make([]taintModel, 0)
		for _, taint := range utils.ValueOrEmpty(ng.Taints) {
			taints = append(taints, taintModel{
				Effect: types.StringValue(string(taint.Effect)),
				Key:    types.StringValue(taint.Key),
				Value:  types.StringValue(taint.Value),
			})
		}

		data.Taint, diags = types.SetValueFrom(ctx, data.Taint.ElementType(ctx), taints)
		respDiagnostics.Append(diags...)
	}

	data.UtilityNetworkAccess = types.BoolValue(utils.ValueOrEmpty(ng.UtilityNetworkAccess))

	return respDiagnostics
}

func setNodeGroupStorageEncryption(current types.String, apiValue *v9.KubernetesStorageEncryption) types.String {
	if value := utils.ValueOrEmpty(apiValue); value != "" {
		return types.StringValue(string(value))
	}

	// Replace empty string and unknown values with null. Validation does not allow empty strings for storage encryption, so empty strings value should be coming from state instead of the config.
	if current.ValueString() == "" {
		return types.StringNull()
	}

	return current
}

func buildCustomPlan(ctx context.Context, dataCustomPlans types.List) (*v9.KubernetesNodeGroupCustomPlan, diag.Diagnostics) {
	var planCustomPlans []customPlanModel
	respDiagnostics := dataCustomPlans.ElementsAs(ctx, &planCustomPlans, false)

	if len(planCustomPlans) == 0 {
		return nil, respDiagnostics
	}

	plan := planCustomPlans[0]

	return &v9.KubernetesNodeGroupCustomPlan{
		Cores:       int32(plan.Cores.ValueInt64()),
		Memory:      int32(plan.Memory.ValueInt64()),
		StorageSize: int32(plan.StorageSize.ValueInt64()),
		StorageTier: buildStorageTier(plan.StorageTier),
	}, respDiagnostics
}

func buildGPUPlan(ctx context.Context, dataGPUPlans types.List) (*v9.KubernetesNodeGroupGPUPlan, diag.Diagnostics) {
	var planGPUPlans []gpuPlanModel
	respDiagnostics := dataGPUPlans.ElementsAs(ctx, &planGPUPlans, false)

	if len(planGPUPlans) == 0 {
		return nil, respDiagnostics
	}

	plan := planGPUPlans[0]

	// For GPU plans, only storage configuration is allowed
	return &v9.KubernetesNodeGroupGPUPlan{
		StorageSize: int32(plan.StorageSize.ValueInt64()),
		StorageTier: buildStorageTier(plan.StorageTier),
	}, respDiagnostics
}

func buildCloudNativePlan(ctx context.Context, dataCloudNativePlans types.List) (*v9.KubernetesNodeGroupCloudNativePlan, diag.Diagnostics) {
	var planCloudNativePlans []cloudNativePlanModel
	respDiagnostics := dataCloudNativePlans.ElementsAs(ctx, &planCloudNativePlans, false)

	if len(planCloudNativePlans) == 0 {
		return nil, respDiagnostics
	}

	plan := planCloudNativePlans[0]

	// For Cloud Native plans, only storage configuration is allowed
	return &v9.KubernetesNodeGroupCloudNativePlan{
		StorageSize: int32(plan.StorageSize.ValueInt64()),
		StorageTier: buildStorageTier(plan.StorageTier),
	}, respDiagnostics
}

func buildStorageTier(value types.String) *v9.KubernetesStorageTier {
	if value.ValueString() == "" {
		return nil
	}
	tier := v9.KubernetesStorageTier(value.ValueString())
	return &tier
}

func buildNodeUpdates(ctx context.Context, dataNodeUpdates types.List) (*v9.KubernetesNodeUpdates, diag.Diagnostics) {
	var planNodeUpdates []nodeUpdatesModel
	respDiagnostics := dataNodeUpdates.ElementsAs(ctx, &planNodeUpdates, false)

	if len(planNodeUpdates) == 0 {
		return nil, respDiagnostics
	}

	nodeUpdates := planNodeUpdates[0]

	return &v9.KubernetesNodeUpdates{
		KubernetesPatches: nodeUpdates.KubernetesPatches.ValueBool(),
		ScheduleDow:       v9.KubernetesNodeUpdatesScheduleDow(nodeUpdates.ScheduleDow.ValueString()),
		ScheduleTime:      nodeUpdates.ScheduleTime.ValueString(),
	}, respDiagnostics
}

func buildKubeletArgs(ctx context.Context, dataKubeletArgs types.Set) ([]v9.KubernetesKubeletArg, diag.Diagnostics) {
	var planKubeletArgs []kubeletArgModel
	respDiagnostics := dataKubeletArgs.ElementsAs(ctx, &planKubeletArgs, false)
	kubeletArgs := make([]v9.KubernetesKubeletArg, 0)

	for _, kubeletArg := range planKubeletArgs {
		kubeletArgs = append(kubeletArgs, v9.KubernetesKubeletArg{
			Key:   kubeletArg.Key.ValueString(),
			Value: kubeletArg.Value.ValueString(),
		})
	}

	return kubeletArgs, respDiagnostics
}

func buildTaints(ctx context.Context, dataTaints types.Set) ([]v9.KubernetesTaint, diag.Diagnostics) {
	var planTaints []taintModel
	respDiagnostics := dataTaints.ElementsAs(ctx, &planTaints, false)
	taints := make([]v9.KubernetesTaint, 0)

	for _, taint := range planTaints {
		taints = append(taints, v9.KubernetesTaint{
			Effect: v9.KubernetesEffect(taint.Effect.ValueString()),
			Key:    taint.Key.ValueString(),
			Value:  taint.Value.ValueString(),
		})
	}

	return taints, respDiagnostics
}

// nonEmptyPointer returns nil for empty slices so that they are omitted from the request body.
func nonEmptyPointer[T any](s []T) *[]T {
	if len(s) == 0 {
		return nil
	}
	return &s
}

func waitForNodeGroupRunning(ctx context.Context, client *v9.ClientWithResponses, clusterUUID uuid.UUID, name string) (*v9.KubernetesNodeGroupDetails, diag.Diagnostics) {
	const summary = "Error while waiting for Kubernetes node group to be in running state"

	serverErrors := 0
	for attempt := 0; ; attempt++ {
		apiResp, err := client.GetKubernetesClusterNodeGroupWithResponse(ctx, clusterUUID, name)
		if err != nil {
			return nil, kubernetesError(summary, err)
		}

		switch status := apiResp.StatusCode(); {
		case status == http.StatusOK && apiResp.JSON200 != nil:
			serverErrors = 0
			if state := apiResp.JSON200.State; state != nil && *state == v9.KubernetesNodeGroupStateRunning {
				return apiResp.JSON200, nil
			}
		// Ignore first 404 responses to avoid errors caused by possible false NOT_FOUND responses right after creation.
		case status == http.StatusNotFound && attempt < nodeGroupMaxRetriesOnErrors:
		case status >= http.StatusInternalServerError && serverErrors < nodeGroupMaxRetriesOnErrors:
			serverErrors++
		default:
			return nil, kubernetesStatusError(summary, apiResp.Status(), apiResp.Body)
		}

		select {
		case <-ctx.Done():
			return nil, kubernetesError(summary, ctx.Err())
		case <-time.After(nodeGroupPollInterval):
		}
	}
}

func waitForNodeGroupToBeDeleted(ctx context.Context, client *v9.ClientWithResponses, clusterUUID uuid.UUID, name string) diag.Diagnostics {
	const summary = "Error waiting for node group to be deleted"

	for {
		apiResp, err := client.GetKubernetesClusterNodeGroupWithResponse(ctx, clusterUUID, name)
		if err != nil {
			return kubernetesError(summary, err)
		}

		if apiResp.StatusCode() == http.StatusNotFound {
			return nil
		}

		if apiResp.StatusCode() != http.StatusOK || apiResp.JSON200 == nil {
			return kubernetesStatusError(summary, apiResp.Status(), apiResp.Body)
		}

		details := map[string]any{"resource": "node-group", "name": name}
		if state := apiResp.JSON200.State; state != nil {
			details["state"] = *state
		}
		tflog.Info(ctx, "waiting for resource to be deleted", details)

		select {
		case <-ctx.Done():
			return kubernetesError(summary, ctx.Err())
		case <-time.After(nodeGroupPollInterval):
		}
	}
}
