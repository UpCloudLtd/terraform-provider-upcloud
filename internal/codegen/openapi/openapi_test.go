package openapi_test

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/getkin/kin-openapi/openapi3"
)

func v9dir(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/UpCloudLtd/upcloud-go-api/v9").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func testOperation(t *testing.T, doc *openapi3.T) {
	t.Helper()
	find := func(opID, section, jsonPath string) openapi.Field {
		t.Helper()
		op, err := openapi.LookupOperation(doc, opID)
		if err != nil {
			t.Fatal(err)
		}
		fs := map[string][]openapi.Field{"params": op.Params, "body": op.Body}[section]
		if fs == nil {
			fs = op.Responses[section]
		}
		for _, f := range fs {
			if f.JSONPath == jsonPath {
				return f
			}
		}
		t.Fatalf("%s %s: no %s", opID, section, jsonPath)
		return openapi.Field{}
	}
	for _, c := range []struct {
		op, section, json string
		want              openapi.Field
	}{
		// storage_device[] is an allOf in the openapi. MergeSchemas expands it.
		{
			"createServer", "body", "server.storage_devices.storage_device[].address",
			openapi.Field{GoPath: ".Server.StorageDevices.StorageDevice[i].Address", Kind: openapi.Scalar, IsPointer: true, Type: "string"},
		},
		{"createServer", "body", "server.hostname", openapi.Field{GoPath: ".Server.Hostname", Kind: openapi.Scalar, Type: "string", Ref: "serverHostname", Required: true}},
		{"createServer", "body", "server.core_number", openapi.Field{GoPath: ".Server.CoreNumber", Kind: openapi.Scalar, IsPointer: true, Type: "integer", Format: "int32", Ref: "serverCoreNumber"}},
		{"createServer", "body", "server.labels.label", openapi.Field{GoPath: ".Server.Labels.Label", Kind: openapi.Array, IsPointer: true, Items: "object"}},
		{
			"createServer", "body", "server.ip_addresses.ip_address[].address",
			openapi.Field{GoPath: ".Server.IpAddresses.IpAddress[i].Address", Kind: openapi.Union, IsPointer: true, Ref: "serverIpAddress"},
		},
		// codegen.codecByShape reads Enum.
		{"createServer", "body", "server.firewall", openapi.Field{GoPath: ".Server.Firewall", Kind: openapi.Scalar, IsPointer: true, Type: "string", Enum: []string{"on", "off"}, Ref: "serverBooleanOnoff"}},
		{"createStorage", "body", "storage.size", openapi.Field{GoPath: ".Storage.Size", Kind: openapi.Union, Codec: "unionint", Required: true}},
		// Read sends core_number as a string.
		{"getServer", "200", "server.core_number", openapi.Field{GoPath: ".Server.CoreNumber", Kind: openapi.Scalar, Type: "string", ReadCodec: "intstring", Required: true}},
		{"deleteServer", "params", "path:uuid", openapi.Field{GoPath: "Uuid", Kind: openapi.Scalar, Type: "string", Format: "uuid", Required: true}},
		{"deleteServer", "params", "query:storages", openapi.Field{GoPath: "Params.Storages", Kind: openapi.Scalar, IsPointer: true, Type: "string"}},
	} {
		got := find(c.op, c.section, c.json)
		got.JSONPath, got.GoType, got.ReadOnly, got.Description, got.Terraform = "", "", false, "", nil
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s:\n got %+v\nwant %+v", c.op, c.json, got, c.want)
		}
	}
}

func testCodecOverlay(t *testing.T, doc *openapi3.T) {
	t.Helper()
	acts, err := openapi.CodecActions()
	if err != nil {
		t.Fatal(err)
	}
	if len(acts) == 0 {
		t.Fatal("codec overlay has no actions")
	}
	for _, a := range acts {
		s, err := openapi.OverlayTarget(doc, a.Target)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range a.Update {
			if got := openapi.ExtString(s, k); got != v {
				t.Errorf("%s %s = %q, want %v", a.Target, k, got, v)
			}
		}
	}
	for _, bad := range []string{"$.components.schemas.serverDetails.properties", "$.components.schemas.serverDetails.nope.x"} {
		if _, err := openapi.OverlayTarget(doc, bad); err == nil {
			t.Errorf("OverlayTarget(%s) must fail", bad)
		}
	}
	if openapi.ExtString(nil, "x-codec") != "" {
		t.Fatal("ExtString(nil) must be empty")
	}
}

// Upstream adoption: kin-openapi stores an extension parsed from JSON as a string.
func testExtStringParsed(t *testing.T, doc *openapi3.T) {
	t.Helper()
	var s openapi3.Schema
	if err := json.Unmarshal([]byte(`{"type":"string","x-codec":"yesno"}`), &s); err != nil {
		t.Fatal(err)
	}
	if got := openapi.ExtString(&s, "x-codec"); got != "yesno" {
		t.Fatalf("parsed x-codec = %q, want yesno", got)
	}
}

// Arrays of strings carry their item type, which the login ssh_keys child needs.
func testArrayItems(t *testing.T, doc *openapi3.T) {
	t.Helper()
	op, err := openapi.LookupOperation(doc, "createServer")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range op.Body {
		if f.JSONPath == "server.login_user.ssh_keys.ssh_key" {
			if f.Kind != openapi.Array || f.Items != "string" {
				t.Fatalf("ssh_key = %+v, want an array of strings", f)
			}
			return
		}
	}
	t.Fatal("ssh_key not in createServer body")
}

// TestSpec loads the spec once, then runs the checks in parallel on the read-only doc.
func TestSpec(t *testing.T) {
	t.Parallel()
	doc, err := openapi.Load(v9dir(t))
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name string
		fn   func(*testing.T, *openapi3.T)
	}{
		{"TestOperation", testOperation},
		{"TestCodecOverlay", testCodecOverlay},
		{"TestExtStringParsed", testExtStringParsed},
		{"TestArrayItems", testArrayItems},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.fn(t, doc)
		})
	}
}
