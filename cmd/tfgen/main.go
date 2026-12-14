// Command tfgen writes the binding code for resource YAML files. x.yaml becomes x_gen.go.
// Each file names its operations, and the generator derives the attributes from the v9 spec.
//
//	go run github.com/UpCloudLtd/terraform-provider-upcloud/cmd/tfgen <v9 module dir> <package> <resource.yaml>...
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen"
	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/safefile"
	"github.com/getkin/kin-openapi/openapi3"
)

// generatedMode is the permission of the generated files.
const generatedMode os.FileMode = 0o600

// exitUsage is the exit code of a wrong command line.
const exitUsage = 2

// minArgs is the program name, the v9 module dir, the package and at least one resource file.
const minArgs = 4

func main() {
	if len(os.Args) < minArgs {
		fmt.Fprintln(os.Stderr, "usage: tfgen <v9 module dir> <package> <resource.yaml>...")
		os.Exit(exitUsage)
	}
	doc, err := openapi.Load(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, in := range os.Args[3:] {
		if strings.HasSuffix(in, openapi.OverlaySuffix) {
			continue // *.yaml also matches an x-terraform overlay, which openapi.Load has applied
		}
		if err := run(doc, in, os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

// run writes x_gen.go for x.yaml.
func run(doc *openapi3.T, in, pkg string) error {
	config, err := codegen.LoadResource(doc, in)
	if err != nil {
		return fmt.Errorf("load resource mapping: %w", err)
	}
	out := strings.TrimSuffix(in, ".yaml") + "_gen.go"
	src, err := codegen.Generate(doc, pkg, config)
	if err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	if err := safefile.WriteFile(out, src, generatedMode); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	return nil
}
