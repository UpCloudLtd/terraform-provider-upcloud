package codegen

import (
	"errors"
	"fmt"
	"go/token"
	"regexp"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

var terraformName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func validateConfig(pkg string, config ResourceConfig) error {
	if !token.IsIdentifier(pkg) || pkg == "_" {
		return fmt.Errorf("invalid Go package name %q", pkg)
	}
	if !terraformName.MatchString(config.Name) {
		return fmt.Errorf("invalid resource name %q", config.Name)
	}
	if config.Create == "" || config.Read == "" {
		return errors.New("create and read operations are required")
	}
	if config.SchemaVersion < 0 {
		return errors.New("schema_version must not be negative")
	}
	return validateAttributes(config.Attributes, "")
}

func validateAttributes(attributes []AttributeConfig, parent string) error {
	names := make(map[string]bool, len(attributes))
	fields := make(map[string]string, len(attributes))
	for _, attribute := range attributes {
		path := Join(parent, attribute.Name)
		if !terraformName.MatchString(attribute.Name) {
			return fmt.Errorf("attribute %q: invalid Terraform name", path)
		}
		if names[attribute.Name] {
			return fmt.Errorf("attribute %q: duplicate name", path)
		}
		names[attribute.Name] = true
		field := GoName(attribute.Name)
		if previous, exists := fields[field]; exists {
			return fmt.Errorf("attribute %q: Go field %s conflicts with %q", path, field, previous)
		}
		fields[field] = attribute.Name
	}
	for _, attribute := range attributes {
		if err := validateAttribute(attribute, attributes, parent); err != nil {
			return fmt.Errorf("attribute %q: %w", Join(parent, attribute.Name), err)
		}
		if err := validateAttributes(attribute.Attributes, Join(parent, attribute.Name)); err != nil {
			return err
		}
	}
	return nil
}

func validateAttribute(attribute AttributeConfig, siblings []AttributeConfig, parent string) error {
	switch attribute.Codec {
	case "", codecLabels, codecTags, codecStorageAddress, "simple_backup":
	default:
		return fmt.Errorf("unknown codec %q", attribute.Codec)
	}
	// Codec and block attributes emit no Sensitive flag, so they would leak the value.
	if attribute.Sensitive && (attribute.Codec != "" || attribute.Block != "" || len(attribute.Attributes) > 0) {
		return errors.New("sensitive is for plain scalar attributes, not codecs or blocks")
	}
	if attribute.Codec != "" && anySensitive(attribute.Attributes) {
		return fmt.Errorf("codec %q emits no Sensitive flag for its children", attribute.Codec)
	}
	if attribute.CreateOnly && attribute.ResponseOnly {
		return errors.New("create_only and response_only are exclusive")
	}
	if attribute.Computed && attribute.NoComputed {
		return errors.New("computed and no_computed are exclusive")
	}
	if attribute.ProviderOnly && (attribute.Path != "" || attribute.BodyPath != "" || attribute.ResponsePath != "" || attribute.Codec != "" || len(attribute.Attributes) > 0) {
		return errors.New("provider_only cannot also map an API field")
	}
	if attribute.CreateDefault != "" {
		if parent != "" || attribute.CreateDefault != "SetManagedTitle" {
			return fmt.Errorf("unsupported create_default %q", attribute.CreateDefault)
		}
		if _, ok := namedAttribute(siblings, attribute.CreateDefaultFrom); !ok {
			return fmt.Errorf("create_default_from %q does not name a sibling", attribute.CreateDefaultFrom)
		}
	}
	if attribute.ReadMatch != "" {
		target, ok := namedAttribute(siblings, attribute.ReadMatchOf)
		if !ok || target.Block != blockList {
			return fmt.Errorf("read_match_of %q must name a list block", attribute.ReadMatchOf)
		}
		if _, ok := namedAttribute(target.Attributes, "id"); !ok {
			return fmt.Errorf("read_match_of %q needs an id attribute", attribute.ReadMatchOf)
		}
	}
	// A nested list child or a top-level block would ignore the flag. objectChild rejects object children.
	if attribute.EmptyIfAbsent && (strings.Contains(parent, ".") || parent == "" && attribute.Block != "") {
		return errors.New("empty_if_absent is for top-level scalars and children of a top-level list block")
	}
	// listLiteral reads these children another way and would ignore the flag.
	if attribute.EmptyIfAbsent && (attribute.FirstOf != "" || attribute.CreateOnly || attribute.ProviderOnly || attribute.Codec != "") {
		return errors.New("empty_if_absent needs a plain response-backed child")
	}
	return nil
}

func (g *resolver) validateReferences() error {
	for _, attribute := range g.res.Attributes {
		if attribute.CreateDefault != "" {
			source, _ := namedAttribute(g.res.Attributes, attribute.CreateDefaultFrom)
			if typ, err := g.scalarType(source, ""); err != nil || typ != tfString {
				return fmt.Errorf("%s: create_default_from %q must name a String attribute", attribute.Name, source.Name)
			}
		}
		if attribute.ReadMatch != "" {
			target, _ := namedAttribute(g.res.Attributes, attribute.ReadMatchOf)
			id, _ := namedAttribute(target.Attributes, "id")
			if typ, err := g.scalarType(id, target.Path+"[]"); err != nil || typ != tfString {
				return fmt.Errorf("%s: read_match_of %q needs a String id", attribute.Name, target.Name)
			}
		}
	}
	return nil
}

func (g *resolver) scalarType(attribute AttributeConfig, prefix string) (string, error) {
	if attribute.ProviderOnly {
		return attribute.Type, nil
	}
	if attribute.Codec != "" || len(attribute.Attributes) > 0 {
		return "", fmt.Errorf("%s is not a scalar", attribute.Name)
	}
	field, ok := g.bodyAt(Join(prefix, attribute.Path))
	if !ok || attribute.ResponseOnly {
		field = g.resp[Join(prefix, attribute.respPath())]
	}
	if field.Kind == openapi.Map {
		return "Map", nil
	}
	conversion, err := CodecFor(field)
	return conversion.TF, err
}

func namedAttribute(attributes []AttributeConfig, name string) (AttributeConfig, bool) {
	for _, attribute := range attributes {
		if attribute.Name == name {
			return attribute, true
		}
	}
	return AttributeConfig{}, false
}

func anySensitive(attributes []AttributeConfig) bool {
	for _, a := range attributes {
		if a.Sensitive || anySensitive(a.Attributes) {
			return true
		}
	}
	return false
}
