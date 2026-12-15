package codegen

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/safefile"
	"github.com/getkin/kin-openapi/openapi3"
	"go.yaml.in/yaml/v3"
)

// LoadResource reads one resource file and derives its mapping from the spec, see Derive.
func LoadResource(doc *openapi3.T, path string) (ResourceConfig, error) {
	raw, err := safefile.ReadFile(path)
	if err != nil {
		return ResourceConfig{}, fmt.Errorf("%s: %w", path, err)
	}
	res, err := parseEntry(raw)
	if err != nil {
		return ResourceConfig{}, fmt.Errorf("%s: %w", path, err)
	}
	config, err := Derive(doc, res)
	if err != nil {
		return ResourceConfig{}, fmt.Errorf("%s: %w", path, err)
	}
	return config, nil
}

// parseEntry decodes a resource file. It rejects unknown keys and extra documents.
func parseEntry(raw []byte) (resourceEntry, error) {
	var res resourceEntry
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&res); err != nil {
		return resourceEntry{}, fmt.Errorf("decode resource: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return resourceEntry{}, errors.New("resource must contain exactly one YAML document")
	}
	if err := checkExtKeys(res.Attributes); err != nil {
		return resourceEntry{}, fmt.Errorf("decode resource: %w", err)
	}
	return res, nil
}
