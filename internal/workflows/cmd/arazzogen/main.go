// Command arazzogen writes Go code for the Arazzo workflows in a file.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/workflows/internal/arazzogen"
)

func main() {
	in := flag.String("in", "", "Arazzo file to read")
	out := flag.String("out", "", "Go file to write")
	specPath := flag.String("spec", "", "OpenAPI JSON file of the API that the workflows call")
	shared := flag.Bool("shared", false, "another file of the package holds the runtime: leave it out")
	flag.Parse()
	if *in == "" || *out == "" || *specPath == "" {
		log.Fatal("usage: arazzogen -in FILE.arazzo.yaml -spec SPEC.json -out FILE.go")
	}
	src, err := os.ReadFile(*in)
	if err != nil {
		log.Fatal(err)
	}
	spec, err := os.ReadFile(*specPath)
	if err != nil {
		log.Fatal(err)
	}
	generate := arazzogen.Generate
	if *shared {
		generate = arazzogen.GenerateShared
	}
	code, err := generate(filepath.Base(*in), src, spec)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, code, 0o600); err != nil {
		log.Fatal(err)
	}
}
