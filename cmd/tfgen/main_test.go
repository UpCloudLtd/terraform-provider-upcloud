package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen"
	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/safefile"
)

// TestGolden checks that each internal/service/containerregistry/x_gen.go is the tfgen output for x.yaml.
// It reads only the registry package: other upstream YAML files are not tfgen inputs.
// The package tests then prove that this output compiles against v9 and works.
func TestGolden(t *testing.T) {
	t.Parallel()
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/UpCloudLtd/upcloud-go-api/v9").Output()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi.Load(strings.TrimSpace(string(dir)))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("../../internal/service/containerregistry/*.yaml")
	if len(files) == 0 {
		t.Fatal("no internal/service/containerregistry/*.yaml")
	}
	for _, in := range files {
		if strings.HasSuffix(in, openapi.OverlaySuffix) {
			continue
		}
		pkg := filepath.Base(filepath.Dir(in))
		r, err := codegen.LoadResource(doc, in)
		if err != nil {
			t.Fatal(err)
		}
		got, err := codegen.Generate(doc, pkg, r)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		want, err := safefile.ReadFile(strings.TrimSuffix(in, ".yaml") + "_gen.go")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is stale: run go generate ./internal/service/%s", in, pkg)
		}
	}
}
