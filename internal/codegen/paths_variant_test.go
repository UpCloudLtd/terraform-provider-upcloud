package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// Two branches share the size path. Only branch 1 makes it a pointer.
func variantFields() []openapi.Field {
	const elem = "server.storage_devices.storage_device[]"
	return []openapi.Field{
		{JSONPath: elem + ".size", GoPath: ".Size", Kind: openapi.Scalar, Variant: "0"},
		{JSONPath: elem + ".size", GoPath: ".Size", Kind: openapi.Scalar, IsPointer: true, Variant: "1"},
		{JSONPath: elem + ".address", GoPath: ".Address", Kind: openapi.Scalar, IsPointer: true},
	}
}

func TestFieldIndexKeepsEveryBranch(t *testing.T) {
	t.Parallel()
	fs := FieldIndex(variantFields())
	if len(fs) != 3 {
		t.Fatalf("FieldIndex has %d entries, want 3", len(fs))
	}
	if !fs["server.storage_devices.storage_device[].size|1"].IsPointer {
		t.Error("branch 1 size lost or wrong")
	}
	if fs["server.storage_devices.storage_device[].size|0"].IsPointer {
		t.Error("branch 0 size wrong")
	}
}

func TestRelativeWriteTargetPicksBranch(t *testing.T) {
	t.Parallel()
	const elem = "server.storage_devices.storage_device[]"
	fs := FieldIndex(variantFields())
	cases := []struct {
		name string
		f    openapi.Field
		want string
	}{
		{"branch 0 is plain", openapi.Field{JSONPath: elem + ".size", Variant: "0"}, "&dst[i].Size"},
		{"branch 1 is a pointer", openapi.Field{JSONPath: elem + ".size", Variant: "1", IsPointer: true}, "tfconv.Alloc(&dst[i].Size)"},
		{"shared field resolves from a branch", openapi.Field{JSONPath: elem + ".address", Variant: "0", IsPointer: true}, "tfconv.Alloc(&dst[i].Address)"},
	}
	for _, c := range cases {
		got, err := RelativeWriteTarget(fs, elem, c.f, "dst[i]")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// storageBranches returns the storage_device fields of three branches. The action of branch
// noAction is left out, and the action of branch ptr is a pointer. Pass "" to keep all.
func storageBranches(noAction, ptr string) []openapi.Field {
	const elem = "server.storage_devices.storage_device[]"
	var fs []openapi.Field
	for _, v := range []string{"0", "1", "2"} {
		fs = append(fs, openapi.Field{JSONPath: elem + ".size", GoPath: ".Size", Variant: v})
		if v == noAction {
			continue
		}
		fs = append(fs, openapi.Field{JSONPath: elem + ".action", GoPath: ".Action", Variant: v, IsPointer: v == ptr})
	}
	return fs
}

func TestListCheckActionInEveryBranch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, noAction, ptr string
		wantErr             bool
	}{
		{"valid", "", "", false},
		{"missing in one branch", "2", "", true},
		{"pointer in one branch", "", "1", true},
	}
	for _, c := range cases {
		g := &resolver{body: FieldIndex(storageBranches(c.noAction, c.ptr))}
		lc := listCtx{
			a:  AttributeConfig{Name: "storage_device", Path: "server.storage_devices.storage_device", Action: "action"},
			f:  openapi.Field{GoPath: ".Server.StorageDevices.StorageDevice"},
			p:  presence{body: true},
			ix: "i",
		}
		_, err := g.listCheck(lc)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", c.name, err, c.wantErr)
		}
	}
}

func TestHasBranchField(t *testing.T) {
	t.Parallel()
	fs := FieldIndex(variantFields())
	if !hasBranchField(fs, "server.storage_devices.storage_device[].size") {
		t.Error("size is a branch field")
	}
	if hasBranchField(fs, "server.storage_devices.storage_device[].address") {
		t.Error("address is shared, not a branch field")
	}
}

func TestInferResponseOnlyKeepsBranchField(t *testing.T) {
	t.Parallel()
	const path = "server.storage_devices.storage_device[].size"
	e := &anchoredEntry{anchors: []anchor{{jsonPath: path, inBody: true}}}
	e.AttributeConfig = AttributeConfig{Name: "size", Path: path}
	if err := inferResponseOnly([]*anchoredEntry{e}, variantFields(), nil); err != nil {
		t.Fatal(err)
	}
	if e.ResponseOnly {
		t.Error("a oneOf branch field was inferred response_only")
	}
}
