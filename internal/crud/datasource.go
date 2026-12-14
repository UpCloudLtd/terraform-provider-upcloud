package crud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// DataOps are the generated functions of one data source with model M.
type DataOps[M any] struct {
	Type   string // the data source type without the provider prefix
	Schema func() schema.Schema
	// Read reads into m, whose configured attributes give the request. It returns false when the
	// object is missing or the read failed.
	Read func(ctx context.Context, c Client, m *M, d *diag.Diagnostics) bool
}

// NewDataSource returns the data source that ops describe.
func NewDataSource[M any](ops DataOps[M]) datasource.DataSource { return &data[M]{ops: ops} }

var _ datasource.DataSourceWithConfigure = &data[struct{}]{}

type data[M any] struct {
	ops    DataOps[M]
	client Client
}

func (r *data[M]) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.ops.Type
}

func (r *data[M]) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = r.ops.Schema()
}

func (r *data[M]) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c, ok := clientFrom(req.ProviderData, &resp.Diagnostics); ok {
		r.client = c
	}
}

func (r *data[M]) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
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
	d.Append(resp.State.Set(ctx, &m)...)
}
