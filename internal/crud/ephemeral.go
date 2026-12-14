package crud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
)

// EphemeralOps are the generated functions of one ephemeral resource with model M.
type EphemeralOps[M any] struct {
	Type   string // the ephemeral resource type without the provider prefix
	Schema func() schema.Schema
	// Read reads into m, whose configured attributes give the request. It returns false when the
	// object is missing or the read failed.
	Read func(ctx context.Context, c Client, m *M, d *diag.Diagnostics) bool
}

// NewEphemeral returns the ephemeral resource that ops describe.
func NewEphemeral[M any](ops EphemeralOps[M]) ephemeral.EphemeralResource {
	return &ephemeralResource[M]{ops: ops}
}

var _ ephemeral.EphemeralResourceWithConfigure = &ephemeralResource[struct{}]{}

type ephemeralResource[M any] struct {
	ops    EphemeralOps[M]
	client Client
}

func (r *ephemeralResource[M]) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.ops.Type
}

func (r *ephemeralResource[M]) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = r.ops.Schema()
}

func (r *ephemeralResource[M]) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	if c, ok := clientFrom(req.ProviderData, &resp.Diagnostics); ok {
		r.client = c
	}
}

func (r *ephemeralResource[M]) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var m M
	d := &resp.Diagnostics
	d.Append(req.Config.Get(ctx, &m)...)
	if d.HasError() {
		return
	}
	if !r.ops.Read(ctx, r.client, &m, d) {
		if !d.HasError() {
			d.AddError(r.ops.Type+" not found", "the API returned 404")
		}
		return
	}
	d.Append(resp.Result.Set(ctx, &m)...)
}
