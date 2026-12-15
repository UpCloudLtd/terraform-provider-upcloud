// Package crud is the default resource lifecycle. Create, update and delete each send one
// request. Create and update then read the resource. Generated code fills Ops for a resource
// whose x-terraform-resource sets lifecycle: default.
package crud

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/workflows"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Client is the API client of the resources.
type Client = *upcloud.ClientWithResponses

// Ops are the generated functions of one resource with model M.
type Ops[M any] struct {
	Type   string // the resource type without the provider prefix, such as router
	Schema func() schema.Schema
	ID     func(*M) types.String
	// Create sends the create request and sets the id of m. It returns false after an error.
	Create func(ctx context.Context, c Client, m *M, d *diag.Diagnostics) bool
	// Read reads the resource into m. It returns false when the resource is gone or the read failed.
	Read func(ctx context.Context, c Client, id types.String, m *M, d *diag.Diagnostics) bool
	// Update is nil when every change replaces the resource. It reports whether it sent a request.
	Update func(ctx context.Context, c Client, m, prior *M, d *diag.Diagnostics) bool
	// Delete reports whether it sent a request and the delete wait should run.
	Delete func(ctx context.Context, c Client, id types.String, d *diag.Diagnostics) bool
	// BeforeCreate is an optional hook that runs before Create, with the plan. An error stops creation.
	BeforeCreate func(ctx context.Context, c Client, m *M, d *diag.Diagnostics)
	// BeforeDelete is an optional hook that runs before Delete, with the state. An error stops the delete.
	BeforeDelete func(ctx context.Context, c Client, m *M, d *diag.Diagnostics)
	// AfterDelete is an optional hook that verifies deletion after the API call.
	AfterDelete func(ctx context.Context, c Client, m *M, d *diag.Diagnostics)
	// SetBy is optional. It sends the attributes that have their own operations, such as the
	// access mode of a container registry. prior is nil after a create. It reports whether it sent
	// a request, so the update wait runs after it.
	SetBy func(ctx context.Context, c Client, m, prior *M, d *diag.Diagnostics) bool
	// Wait holds the optional workflows that run after a create, an update or a delete, until the
	// API has applied the change. Inputs gives their inputs from the id.
	Wait Waits
	// WriteOnly is optional. Its values are null in the plan and the state.
	WriteOnly *WriteOnly[M]
}

// WriteOnly holds the write-only values of a resource. Load copies them from the config into m,
// for the create and the update. Clear sets them back to null before the state is saved.
type WriteOnly[M any] struct {
	Load  func(ctx context.Context, cfg tfsdk.Config, m *M, d *diag.Diagnostics)
	Clear func(m *M)
}

// Workflow is a generated Arazzo workflow, such as workflows.RegistryRunning.
type Workflow func(ctx context.Context, env workflows.Env, inputs map[string]any) (workflows.Outcome, error)

// Waits are the workflows that run after each write. A nil workflow does not run.
type Waits struct {
	Create, Update, Delete Workflow
	// Inputs returns the workflow inputs of the resource with the id. It adds an error to d for a bad id.
	Inputs func(id types.String, d *diag.Diagnostics) map[string]any
}

// Poll is the time between the reads of a wait workflow. Tests set it to 0.
var Poll = 5 * time.Second //nolint:gochecknoglobals // tests set it to 0, as the server package sets its poll

// New returns the resource that ops describe.
func New[M any](ops Ops[M]) resource.Resource { return &res[M]{ops: ops} }

var (
	_ resource.ResourceWithConfigure   = &res[struct{}]{}
	_ resource.ResourceWithImportState = &res[struct{}]{}
)

type res[M any] struct {
	ops    Ops[M]
	client Client
}

func (r *res[M]) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.ops.Type
}

func (r *res[M]) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.ops.Schema()
}

func (r *res[M]) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := clientFrom(req.ProviderData, &resp.Diagnostics); ok {
		r.client = c
	}
}

func (r *res[M]) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m M
	d := &resp.Diagnostics
	d.Append(req.Plan.Get(ctx, &m)...)
	r.loadWriteOnly(ctx, req.Config, &m, d)
	if d.HasError() {
		return
	}
	if r.ops.BeforeCreate != nil {
		r.ops.BeforeCreate(ctx, r.client, &m, d)
	}
	if d.HasError() || !r.ops.Create(ctx, r.client, &m, d) {
		return
	}
	// Save the id first, so a failed wait or read keeps the resource in state: Terraform taints it.
	d.Append(resp.State.SetAttribute(ctx, path.Root("id"), r.ops.ID(&m))...)
	r.wait(ctx, r.ops.Wait.Create, r.ops.ID(&m), d)
	r.setBy(ctx, &m, nil, d)
	r.clearWriteOnly(&m)
	if r.mustRead(ctx, &m, d) {
		d.Append(resp.State.Set(ctx, &m)...)
	}
}

func (r *res[M]) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m M
	d := &resp.Diagnostics
	d.Append(req.State.Get(ctx, &m)...)
	if d.HasError() {
		return
	}
	if id := r.ops.ID(&m); id.IsNull() || id.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	if !r.ops.Read(ctx, r.client, r.ops.ID(&m), &m, d) {
		if !d.HasError() {
			resp.State.RemoveResource(ctx)
		}
		return
	}
	d.Append(resp.State.Set(ctx, &m)...)
}

func (r *res[M]) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state M
	d := &resp.Diagnostics
	d.Append(req.Plan.Get(ctx, &plan)...)
	d.Append(req.State.Get(ctx, &state)...)
	r.loadWriteOnly(ctx, req.Config, &plan, d)
	if d.HasError() {
		return
	}
	if r.ops.Update != nil {
		if r.ops.Update(ctx, r.client, &plan, &state, d) {
			r.wait(ctx, r.ops.Wait.Update, r.ops.ID(&plan), d)
		}
	}
	r.setBy(ctx, &plan, &state, d)
	r.clearWriteOnly(&plan)
	if r.mustRead(ctx, &plan, d) {
		d.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *res[M]) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m M
	d := &resp.Diagnostics
	d.Append(req.State.Get(ctx, &m)...)
	if d.HasError() {
		return
	}
	if r.ops.BeforeDelete != nil {
		r.ops.BeforeDelete(ctx, r.client, &m, d)
		if d.HasError() {
			return
		}
	}
	if r.ops.Delete(ctx, r.client, r.ops.ID(&m), d) {
		r.wait(ctx, r.ops.Wait.Delete, r.ops.ID(&m), d)
	}
	if !d.HasError() && r.ops.AfterDelete != nil {
		r.ops.AfterDelete(ctx, r.client, &m, d)
	}
}

// loadWriteOnly copies the write-only values from cfg into m. It does nothing without WriteOnly.
func (r *res[M]) loadWriteOnly(ctx context.Context, cfg tfsdk.Config, m *M, d *diag.Diagnostics) {
	if r.ops.WriteOnly != nil {
		r.ops.WriteOnly.Load(ctx, cfg, m, d)
	}
}

// clearWriteOnly sets the write-only values of m to null, so the state never holds them.
func (r *res[M]) clearWriteOnly(m *M) {
	if r.ops.WriteOnly != nil {
		r.ops.WriteOnly.Clear(m)
	}
}

// setBy runs SetBy and then the update wait, when SetBy sent a request. It skips after an error.
func (r *res[M]) setBy(ctx context.Context, m, prior *M, d *diag.Diagnostics) {
	if r.ops.SetBy != nil && !d.HasError() && r.ops.SetBy(ctx, r.client, m, prior, d) {
		r.wait(ctx, r.ops.Wait.Update, r.ops.ID(m), d)
	}
}

// wait runs wf with the inputs of id. It skips a nil workflow, and it skips after an error.
func (r *res[M]) wait(ctx context.Context, wf Workflow, id types.String, d *diag.Diagnostics) {
	if wf == nil || d.HasError() {
		return
	}
	inputs := r.ops.Wait.Inputs(id, d)
	if d.HasError() {
		return
	}
	start := time.Now()
	polls := 0
	trace := func(ctx context.Context, req workflows.Request, resp workflows.Response, err error) {
		polls++
		fields := map[string]any{"id": id.ValueString(), "poll": polls, "elapsed": time.Since(start).Round(time.Second).String(), "operation": req.OperationID, "status": resp.Status, "body": clip(resp.Raw)}
		if err != nil {
			fields["error"] = clip([]byte(err.Error()))
		}
		tflog.Debug(ctx, "wait poll", fields)
	}
	tflog.Debug(ctx, "wait start", map[string]any{"id": id.ValueString()})
	out, err := wf(ctx, workflows.NewRun(r.client, Poll).WithTrace(trace).Env(nil, nil), inputs)
	tflog.Debug(ctx, "wait end", map[string]any{"id": id.ValueString(), "polls": polls, "elapsed": time.Since(start).Round(time.Second).String(), "success": err == nil && out.Success})
	if err == nil && out.Success {
		return
	}
	switch {
	case err == nil && out.NotFound != "" && out.Status == http.StatusNotFound:
		d.AddError(out.NotFoundSummary, out.NotFound)
	case err != nil && out.Waiting != "" && ctx.Err() != nil:
		d.AddError(out.Waiting, ctx.Err().Error())
	default:
		detail := fmt.Sprintf("HTTP %d: %s", out.Status, out.Raw)
		if err != nil {
			detail = err.Error()
		}
		if out.Hint != "" {
			detail += ". " + out.Hint
		}
		d.AddError(out.Summary, detail)
	}
}

// clip returns the first 300 bytes of b, for a log line.
func clip(b []byte) string {
	const limit = 300
	if len(b) > limit {
		return string(b[:limit]) + "..."
	}
	return string(b)
}

func (r *res[M]) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// mustRead reads m after a write. A missing resource is an error. It skips the read after an error.
func (r *res[M]) mustRead(ctx context.Context, m *M, d *diag.Diagnostics) bool {
	if d.HasError() {
		return false
	}
	if !r.ops.Read(ctx, r.client, r.ops.ID(m), m, d) {
		if !d.HasError() {
			d.AddError(fmt.Sprintf("%s not found", r.ops.Type), fmt.Sprintf("%s %s is gone after the change", r.ops.Type, r.ops.ID(m).ValueString()))
		}
		return false
	}
	return true
}
