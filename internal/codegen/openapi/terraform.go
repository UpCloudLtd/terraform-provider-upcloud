package openapi

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/safefile"
	"github.com/getkin/kin-openapi/openapi3"
)

// overlayGlob finds the overlay of each resource, relative to the module root.
const overlayGlob = "internal/service/*/*" + OverlaySuffix

// OverlaySuffix ends the name of a resource overlay. A resource YAML file has no such suffix.
const OverlaySuffix = ".overlay.yaml"

// propertiesSeg is the overlay target segment before a property name.
const propertiesSeg = "properties"

// TerraformKey is the overlay key on a property: a map from resource name to a list of
// attribute entries. It sits on the property SchemaRef, not on its shared schema, so a
// $ref property keeps its own entries. The resource file, such as container_registry.yaml,
// holds the rest of the mapping.
const TerraformKey = "x-terraform"

// TerraformActions parses the resource overlays, internal/service/*/*.overlay.yaml, in name order.
func TerraformActions() ([]OverlayAction, error) {
	root, err := moduleRoot()
	if err != nil {
		return nil, err
	}
	// The pattern applies below root only, so a root such as /src/[poc] stays literal.
	files, err := fs.Glob(os.DirFS(root), overlayGlob)
	if err != nil {
		return nil, fmt.Errorf("terraform overlay: %w", err)
	}
	var acts []OverlayAction
	for _, f := range files {
		raw, err := safefile.ReadFile(filepath.Join(root, f))
		if err != nil {
			return nil, fmt.Errorf("terraform overlay: %w", err)
		}
		a, err := parseOverlay(raw, filepath.Base(f))
		if err != nil {
			return nil, err
		}
		acts = append(acts, a...)
	}
	return acts, nil
}

// moduleRoot returns the nearest directory at or above the working directory that has go.mod.
// shortcut: the generator and its tests run inside the module, as go generate and go test do.
// Pass the root explicitly if the generator ever runs outside it.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("terraform overlay: %w", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("terraform overlay: no go.mod above the working directory")
		}
		dir = parent
	}
}

// applyTerraform adds the entries of the resource overlays to the spec.
// Two actions on one property merge: their lists per resource join.
func applyTerraform(doc *openapi3.T) error {
	acts, err := TerraformActions()
	if err != nil {
		return err
	}
	for _, a := range acts {
		if err := applyTerraformAction(doc, a); err != nil {
			return fmt.Errorf("terraform overlay: %s: %w", a.Target, err)
		}
	}
	return nil
}

func applyTerraformAction(doc *openapi3.T, a OverlayAction) error {
	for k := range a.Update {
		if k != TerraformKey {
			return fmt.Errorf("unknown key %s", k)
		}
	}
	v, ok := a.Update[TerraformKey]
	if !ok {
		return nil
	}
	ref, err := SchemaRefTarget(doc, a.Target)
	if err != nil {
		return err
	}
	byResource, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("%s must be a map", TerraformKey)
	}
	if ref.Extensions == nil {
		ref.Extensions = map[string]any{}
	}
	merged, _ := ref.Extensions[TerraformKey].(map[string]any)
	if merged == nil {
		merged = map[string]any{}
	}
	for name, entries := range byResource {
		list, ok := entries.([]any)
		if !ok {
			return fmt.Errorf("%s.%s must be a list", TerraformKey, name)
		}
		prev, _ := merged[name].([]any)
		merged[name] = append(prev, list...)
	}
	ref.Extensions[TerraformKey] = merged
	return nil
}

// SchemaRefTarget returns the property SchemaRef at a target such as
// "$.components.schemas.serverStorageDevices.properties.storage_device.items.properties.storage".
// The walk follows $ref values. A property also matches in an allOf member.
// The target must end in a property: the field walk reads only property refs.
// shortcut: reads only properties and items segments, not full JSONPath. Upgrade
// when an entry needs another segment.
func SchemaRefTarget(doc *openapi3.T, target string) (*openapi3.SchemaRef, error) {
	rest, ok := strings.CutPrefix(target, "$.components.schemas.")
	if !ok {
		return nil, fmt.Errorf("unsupported target %s", target)
	}
	segs := strings.Split(rest, ".")
	if len(segs) < 3 || segs[len(segs)-2] != propertiesSeg {
		return nil, fmt.Errorf("%s does not end in a property", target)
	}
	ref := doc.Components.Schemas[segs[0]]
	if ref == nil || ref.Value == nil {
		return nil, fmt.Errorf("%s is not a component schema", segs[0])
	}
	for i := 1; i < len(segs); i++ {
		s := ref.Value
		switch {
		case segs[i] == "items" && s.Items != nil:
			ref = s.Items
		case segs[i] == propertiesSeg && i+1 < len(segs):
			i++
			ref = property(s, segs[i])
		case strings.HasPrefix(segs[i], "oneOf[") && strings.HasSuffix(segs[i], "]"):
			ref = oneOfBranch(s, segs[i])
		default:
			ref = nil
		}
		if ref == nil || ref.Value == nil {
			return nil, fmt.Errorf("no schema at segment %d of %s", i, target)
		}
	}
	return ref, nil
}

// oneOfBranch returns the branch of a oneOf segment such as "oneOf[1]", or nil when the index is bad.
func oneOfBranch(s *openapi3.Schema, seg string) *openapi3.SchemaRef {
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(seg, "oneOf["), "]"))
	if err != nil || n < 0 || n >= len(s.OneOf) {
		return nil
	}
	return s.OneOf[n]
}

// property finds a property of a schema or of one of its allOf members.
func property(s *openapi3.Schema, name string) *openapi3.SchemaRef {
	if p := s.Properties[name]; p != nil {
		return p
	}
	for _, m := range s.AllOf {
		if m.Value != nil {
			if p := property(m.Value, name); p != nil {
				return p
			}
		}
	}
	return nil
}
