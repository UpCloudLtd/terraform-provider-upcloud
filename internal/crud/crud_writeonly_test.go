package crud_test

import (
	"context"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/crud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type writeOnlyModel struct {
	ID     types.String `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	Secret types.String `tfsdk:"secret"`
}

func writeOnlySchema() schema.Schema {
	return schema.Schema{Attributes: map[string]schema.Attribute{
		"id":     schema.StringAttribute{Computed: true},
		"name":   schema.StringAttribute{Required: true},
		"secret": schema.StringAttribute{Optional: true, Sensitive: true, WriteOnly: true},
	}}
}

// writeOnlyObject returns the raw value of m, for a plan, a config or a state.
func writeOnlyObject(t *testing.T, m writeOnlyModel) tftypes.Value {
	t.Helper()
	ctx := context.Background()
	st := tfsdk.State{Schema: writeOnlySchema(), Raw: tftypes.NewValue(writeOnlySchema().Type().TerraformType(ctx), nil)}
	if d := st.Set(ctx, &m); d.HasError() {
		t.Fatal(d)
	}
	return st.Raw
}

// TestWriteOnlySentButNotStored checks that create and update send the write-only value from the
// config, and that the state keeps it null.
func TestWriteOnlySentButNotStored(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var sent, setBy []string
	readSawSecret := false
	ops := crud.Ops[writeOnlyModel]{
		Type:   "test",
		Schema: writeOnlySchema,
		ID:     func(m *writeOnlyModel) types.String { return m.ID },
		Create: func(_ context.Context, _ crud.Client, m *writeOnlyModel, _ *diag.Diagnostics) bool {
			m.ID = types.StringValue("1")
			sent = append(sent, m.Secret.ValueString())
			return true
		},
		Read: func(_ context.Context, _ crud.Client, _ types.String, m *writeOnlyModel, _ *diag.Diagnostics) bool {
			readSawSecret = readSawSecret || !m.Secret.IsNull()
			return true
		},
		Update: func(_ context.Context, _ crud.Client, m, _ *writeOnlyModel, _ *diag.Diagnostics) bool {
			sent = append(sent, m.Secret.ValueString())
			return true
		},
		SetBy: func(_ context.Context, _ crud.Client, m, _ *writeOnlyModel, _ *diag.Diagnostics) bool {
			setBy = append(setBy, m.Secret.ValueString())
			return false
		},
		Delete: func(context.Context, crud.Client, types.String, *diag.Diagnostics) bool { return true },
		WriteOnly: &crud.WriteOnly[writeOnlyModel]{
			Load: func(_ context.Context, cfg tfsdk.Config, m *writeOnlyModel, d *diag.Diagnostics) {
				d.Append(cfg.GetAttribute(ctx, path.Root("secret"), &m.Secret)...)
			},
			Clear: func(m *writeOnlyModel) { m.Secret = types.StringNull() },
		},
	}
	r := crud.New(ops)
	s := writeOnlySchema()

	// Create: the plan has no secret, the config has it.
	plan := tfsdk.Plan{Schema: s, Raw: writeOnlyObject(t, writeOnlyModel{ID: types.StringUnknown(), Name: types.StringValue("n"), Secret: types.StringNull()})}
	cfg := tfsdk.Config{Schema: s, Raw: writeOnlyObject(t, writeOnlyModel{ID: types.StringNull(), Name: types.StringValue("n"), Secret: types.StringValue("s3cret")})}
	create := resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan, Config: cfg}, &create)
	if create.Diagnostics.HasError() {
		t.Fatal(create.Diagnostics)
	}
	assertNoSecret(t, create.State, "1")

	// Update: the plan has no secret, the config has a new one.
	newCfg := tfsdk.Config{Schema: s, Raw: writeOnlyObject(t, writeOnlyModel{ID: types.StringNull(), Name: types.StringValue("n"), Secret: types.StringValue("new")})}
	upd := resource.UpdateResponse{State: create.State}
	r.Update(ctx, resource.UpdateRequest{
		Plan:   tfsdk.Plan{Schema: s, Raw: writeOnlyObject(t, writeOnlyModel{ID: types.StringValue("1"), Name: types.StringValue("n"), Secret: types.StringNull()})},
		State:  create.State,
		Config: newCfg,
	}, &upd)
	if upd.Diagnostics.HasError() {
		t.Fatal(upd.Diagnostics)
	}
	assertNoSecret(t, upd.State, "1")

	if got := strings.Join(sent, ","); got != "s3cret,new" {
		t.Fatalf("want the config secrets sent in order, got %q", got)
	}
	if got := strings.Join(setBy, ","); got != "s3cret,new" {
		t.Fatalf("want SetBy to get the config secrets, got %q", got)
	}
	if readSawSecret {
		t.Fatal("the read after a write got the write-only value")
	}
}

// TestWriteOnlyFailedCreateKeepsNoSecret checks that a failed create leaves no secret in state.
func TestWriteOnlyFailedCreateKeepsNoSecret(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ops := crud.Ops[writeOnlyModel]{
		Type:   "test",
		Schema: writeOnlySchema,
		ID:     func(m *writeOnlyModel) types.String { return m.ID },
		Create: func(_ context.Context, _ crud.Client, m *writeOnlyModel, d *diag.Diagnostics) bool {
			m.ID = types.StringValue("1")
			d.AddError("boom", "create failed")
			return false
		},
		Read:   func(context.Context, crud.Client, types.String, *writeOnlyModel, *diag.Diagnostics) bool { return true },
		Delete: func(context.Context, crud.Client, types.String, *diag.Diagnostics) bool { return true },
		WriteOnly: &crud.WriteOnly[writeOnlyModel]{
			Load: func(_ context.Context, cfg tfsdk.Config, m *writeOnlyModel, d *diag.Diagnostics) {
				d.Append(cfg.GetAttribute(ctx, path.Root("secret"), &m.Secret)...)
			},
			Clear: func(m *writeOnlyModel) { m.Secret = types.StringNull() },
		},
	}
	s := writeOnlySchema()
	plan := tfsdk.Plan{Schema: s, Raw: writeOnlyObject(t, writeOnlyModel{ID: types.StringUnknown(), Name: types.StringValue("n"), Secret: types.StringNull()})}
	cfg := tfsdk.Config{Schema: s, Raw: writeOnlyObject(t, writeOnlyModel{ID: types.StringNull(), Name: types.StringValue("n"), Secret: types.StringValue("s3cret")})}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	crud.New(ops).Create(ctx, resource.CreateRequest{Plan: plan, Config: cfg}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("want the create error")
	}
	if strings.Contains(resp.State.Raw.String(), "s3cret") {
		t.Fatalf("the state holds the write-only value: %s", resp.State.Raw)
	}
}

func assertNoSecret(t *testing.T, st tfsdk.State, wantID string) {
	t.Helper()
	ctx := context.Background()
	var m writeOnlyModel
	if d := st.Get(ctx, &m); d.HasError() {
		t.Fatal(d)
	}
	if m.ID.ValueString() != wantID || !m.Secret.IsNull() {
		t.Fatalf("want id %q and a null secret, got id %v secret %v", wantID, m.ID, m.Secret)
	}
	if strings.Contains(st.Raw.String(), "s3cret") || strings.Contains(st.Raw.String(), "new") {
		t.Fatalf("the state holds the write-only value: %s", st.Raw)
	}
}
