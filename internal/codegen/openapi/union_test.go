package openapi_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
)

// shortcut: loads the spec without the codec and server overlays. The server overlay targets storage_device fields that v117 moved into oneOf branches. Upgrade with the overlay port in step 4.
func TestStorageDeviceVariants(t *testing.T) { //nolint:paralleltest // codegen.Generate shares global state with TestSpec.
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/UpCloudLtd/upcloud-go-api/v9").Output()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromFile(strings.TrimSpace(string(out)) + "/generator/openapi/spec.json")
	if err != nil {
		t.Fatal(err)
	}
	// The empty config fails in the Go formatter. The schema state is still set.
	if _, err := codegen.Generate(doc, codegen.Configuration{}); err != nil {
		t.Log("codegen:", err)
	}
	op, err := openapi.LookupOperation(doc, "createServer")
	if err != nil {
		t.Fatal(err)
	}
	base := ".Server.StorageDevices.StorageDevice[i]"
	want := map[string]string{
		"server.storage_devices.storage_device[].action|0":  base + ".Action",
		"server.storage_devices.storage_device[].size|0":    base + ".Size",
		"server.storage_devices.storage_device[].storage|0": base + ".Storage",
		"server.storage_devices.storage_device[].action|1":  base + ".Action",
		"server.storage_devices.storage_device[].size|1":    base + ".Size",
		"server.storage_devices.storage_device[].storage|1": base + ".Storage",
		"server.storage_devices.storage_device[].action|2":  base + ".Action",
		"server.storage_devices.storage_device[].size|2":    base + ".Size",
		"server.storage_devices.storage_device[].storage|2": base + ".Storage",
	}
	action := map[string]string{"0": "create", "1": "clone", "2": "attach"}
	got := map[string]bool{}
	for _, f := range op.Body {
		if f.JSONPath == "server.hostname" && f.Variant != "" {
			t.Errorf("server.hostname: Variant %q, want empty", f.Variant)
		}
		key := f.JSONPath + "|" + f.Variant
		if _, ok := want[key]; ok {
			if f.GoPath != want[key] {
				t.Errorf("%s: GoPath %q, want %q", key, f.GoPath, want[key])
			}
			got[key] = true
			if f.VariantType != "ServerStorageDevicesStorageDevice"+f.Variant || f.VariantAction != action[f.Variant] {
				t.Errorf("%s: type %q action %q", key, f.VariantType, f.VariantAction)
			}
		}
	}
	for key := range want {
		if !got[key] {
			t.Errorf("no field %s", key)
		}
	}
}
