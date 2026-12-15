package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"bytes"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// testIDFrom checks that id_from sets the id from an attribute, and that it names an attribute.
func testIDFrom(t *testing.T, doc *openapi3.T) {
	t.Helper()
	cfg := ResourceConfig{
		Name: "router", Create: "createRouter", Read: "getRouter", Update: "modifyRouter", Delete: "deleteRouter",
		Lifecycle: lifecycleDefault, IDFrom: "name",
		Attributes: []AttributeConfig{{Name: "id", Path: "router.uuid", ResponseOnly: true}, {Name: "name", Path: "router.name"}},
	}
	got, err := Generate(doc, "router", cfg)
	if err != nil {
		t.Fatal(err)
	}
	// The guard, the error and the assignment must sit together in Create.
	create := bytes.Index(got, []byte("func CreateRouter("))
	update := bytes.Index(got, []byte("func UpdateRouter("))
	if create < 0 || update < create {
		t.Fatal("generated code has no Create before Update")
	}
	body := string(got[create:update])
	for _, w := range []string{
		"if status := r.StatusCode(); status < 200 || status > 299 {",
		`diags.AddError("createRouter", fmt.Sprintf("HTTP %d: %s", status, r.Body))`,
		"return false\n\t}\n\tm.Id = m.Name",
	} {
		if !strings.Contains(body, w) {
			t.Errorf("Create lacks %q", w)
		}
	}
	bad := cfg
	bad.IDFrom = "missing"
	if _, err := Generate(doc, "router", bad); err == nil || !strings.Contains(err.Error(), "is not a String attribute") {
		t.Errorf("unknown id_from: error %v", err)
	}
}
