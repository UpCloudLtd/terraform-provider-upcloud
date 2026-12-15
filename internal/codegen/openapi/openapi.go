// Package openapi loads SDK schemas, overlays, and generated field metadata.
// It reads the specification, overlay, and
// oapi-codegen config shipped in the pinned v9 module, and lists each JSON
// path of an operation with the Go field path v9 generates for it.
//
// Names, pointer flags and allOf merging all come from oapi-codegen's own
// exported functions at the version v9 pins. No reflection.
package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/safefile"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/util"
	"go.yaml.in/yaml/v3"

	_ "embed"
)

//go:embed codec.overlay.yaml
var codecOverlay []byte

// Kind of a Field.
const (
	Scalar = "scalar"
	Object = "object"
	Array  = "array"
	Union  = "union" // oneOf or anyOf: map it in resource YAML
	Map    = "map"   // an object with additionalProperties and no properties: Items is the value type
)

// Field is one node in a request body, response body or parameter list.
// Objects and arrays get a node too, so callers see the pointer on the container.
type Field struct {
	JSONPath      string // server.storage_devices.storage_device[].address
	GoPath        string // .Server.StorageDevices.StorageDevice[i].Address
	Kind          string
	IsPointer     bool     // the last Go field is a pointer
	Nullable      bool     // the last Go field is a nullable.Nullable, which is not a pointer
	Type          string   // OpenAPI type of a scalar: string, integer, number or boolean
	Format        string   // OpenAPI format, e.g. uuid
	Enum          []string // enum values of a string scalar, e.g. yes and no. Nil when one is not a string
	Items         string   // array of scalars: the OpenAPI type of the items, e.g. string
	GoType        string   // scalars and unions: oapi-codegen's type, e.g. ServerCoreNumber or openapi_types.UUID
	Ref           string   // spec schema name when the node is a $ref, e.g. serverBooleanOnoff
	Codec         string   // x-codec of the schema, e.g. yesno. Empty when the schema sets none
	ReadCodec     string   // x-read-codec of the schema: the codec for the read side, e.g. intstring
	Terraform     any      // x-terraform of the property: resource name to Terraform entries. Nil when unset
	Required      bool
	ReadOnly      bool
	Description   string
	Variant       string // oneOf branch that holds the field: its $ref name, or its index. Empty outside a branch
	VariantType   string // Go type of that branch, e.g. ServerStorageDevicesStorageDevice1. Empty outside a branch
	VariantAction string // const action of that branch, e.g. clone. Empty when the branch has none
	// The checks of the spec: Pattern, MinLength and MaxLength of a string, MaxItems of an array.
	Pattern             string
	MinLength           uint64
	MaxLength, MaxItems *uint64
	UniqueItems         bool // MaxItems and UniqueItems: the checks of an array
}

// Load reads the spec with the v9 overlay. It then runs codegen.Generate once
// with v9's models.yaml config and drops the output.
//
// Why: GenerateGoSchema and MergeSchemas read codegen's private globalState
// (typeMapping, is31, initialisms, options). Only Generate sets it. Called
// cold, integer fields panic on a nil typeMapping and 3.1 nullability is wrong.
func Load(v9dir string) (*openapi3.T, error) {
	raw, err := safefile.ReadFile(filepath.Join(v9dir, "generator/config/models.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read models.yaml: %w", err)
	}
	var cfg codegen.Configuration
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("models.yaml: %w", err)
	}
	ov := cfg.OutputOptions.Overlay
	doc, err := util.LoadSwaggerWithOverlay(filepath.Join(v9dir, "generator/openapi/spec.json"),
		util.LoadSwaggerWithOverlayOpts{Path: filepath.Join(v9dir, ov.Path), Strict: ov.Strict != nil && *ov.Strict})
	if err != nil {
		return nil, fmt.Errorf("load spec with overlay: %w", err)
	}
	if err := applyCodecs(doc); err != nil {
		return nil, err
	}
	if err := applyTerraform(doc); err != nil {
		return nil, err
	}
	if _, err := codegen.Generate(doc, cfg); err != nil {
		return nil, fmt.Errorf("prime codegen state: %w", err)
	}
	return doc, nil
}

// applyCodecs sets x- extensions from codec.overlay.yaml on the schemas it targets.
// shortcut: reads only "$.components.schemas.<name>(.properties.<prop>)*" targets
// and their update keys, not the full overlay engine. A property that is a $ref
// shares its schema with every other use of it.
func applyCodecs(doc *openapi3.T) error {
	acts, err := CodecActions()
	if err != nil {
		return err
	}
	for _, a := range acts {
		s, err := OverlayTarget(doc, a.Target)
		if err != nil {
			return err
		}
		if s.Extensions == nil {
			s.Extensions = map[string]any{}
		}
		for k, v := range a.Update {
			if strings.HasPrefix(k, "x-") && strings.HasSuffix(k, "codec") {
				if _, ok := v.(string); !ok {
					return fmt.Errorf("codec overlay: %s %s must be a string", a.Target, k)
				}
			}
			raw, err := json.Marshal(v)
			if err != nil {
				return fmt.Errorf("marshal extension %s: %w", k, err)
			}
			s.Extensions[k] = json.RawMessage(raw) // same type kin-openapi uses for parsed extensions
		}
	}
	return nil
}

// OverlayAction is one entry of codec.overlay.yaml.
type OverlayAction struct {
	Target string         `yaml:"target"`
	Update map[string]any `yaml:"update"`
}

// CodecActions parses codec.overlay.yaml. Unknown keys and empty updates are
// errors, so a typo cannot skip an action silently.
func CodecActions() ([]OverlayAction, error) {
	return parseOverlay(codecOverlay, "codec overlay")
}

// parseOverlay reads the actions of an embedded overlay file.
func parseOverlay(raw []byte, name string) ([]OverlayAction, error) {
	var ov struct {
		Overlay string          `yaml:"overlay"`
		Info    map[string]any  `yaml:"info"`
		Actions []OverlayAction `yaml:"actions"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&ov); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	for _, a := range ov.Actions {
		if len(a.Update) == 0 {
			return nil, fmt.Errorf("%s: %s has no update", name, a.Target)
		}
	}
	return ov.Actions, nil
}

// OverlayTarget returns the schema at a target such as
// "$.components.schemas.createStorageRequest.properties.storage.properties.size".
func OverlayTarget(doc *openapi3.T, target string) (*openapi3.Schema, error) {
	rest, ok := strings.CutPrefix(target, "$.components.schemas.")
	if !ok {
		return nil, fmt.Errorf("codec overlay: unsupported target %s", target)
	}
	segs := strings.Split(rest, ".")
	ref := doc.Components.Schemas[segs[0]]
	if ref == nil || ref.Value == nil {
		return nil, fmt.Errorf("codec overlay: %s is not a component schema", target)
	}
	s := ref.Value
	for i := 1; i < len(segs); i += 2 {
		if i+1 >= len(segs) || segs[i] != propertiesSeg {
			return nil, fmt.Errorf("codec overlay: %s has no property path", target)
		}
		prop := s.Properties[segs[i+1]]
		if prop == nil || prop.Value == nil {
			return nil, fmt.Errorf("codec overlay: %s has no property path", target)
		}
		s = prop.Value
	}
	return s, nil
}

// ExtString returns a string extension of a schema, or "". It reads both the
// overlay form (json.RawMessage) and the form kin-openapi gives an upstream
// extension parsed from JSON (string). Upstream adoption needs the second.
func ExtString(s *openapi3.Schema, key string) string {
	if s == nil {
		return ""
	}
	switch v := s.Extensions[key].(type) {
	case string:
		return v
	case json.RawMessage:
		var out string
		_ = json.Unmarshal(v, &out)
		return out
	}
	return ""
}

// Operation is one operation's binding surface.
type Operation struct {
	Method, Path string
	TypeName     string // CreateServer: v9 has <TypeName>JSONRequestBody, <TypeName>Params, <TypeName>WithResponse
	Params       []Field
	Body         []Field
	Responses    map[string][]Field // "200" -> fields of JSON200
}

// LookupOperation finds an operation by ID and lists its fields.
func LookupOperation(doc *openapi3.T, opID string) (*Operation, error) {
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			// Generate rewrites OperationID in place (createServer -> CreateServer).
			if codegen.SchemaNameToTypeName(op.OperationID) != codegen.SchemaNameToTypeName(opID) {
				continue
			}
			o := &Operation{Method: method, Path: path, TypeName: codegen.SchemaNameToTypeName(opID), Responses: map[string][]Field{}}
			for _, p := range slices.Concat(item.Parameters, op.Parameters) {
				s, err := codegen.GenerateGoSchema(p.Value.Schema, nil)
				if err != nil {
					return nil, fmt.Errorf("parameter %s schema: %w", p.Value.Name, err)
				}
				// Path params are positional <OpId>WithResponse arguments. Query params are <OpId>Params fields.
				gp := codegen.SchemaNameToTypeName(p.Value.Name)
				if p.Value.In == "query" {
					gp = "Params." + gp
				}
				o.Params = append(o.Params, Field{
					JSONPath: p.Value.In + ":" + p.Value.Name, Kind: Scalar, GoPath: gp, GoType: s.TypeDecl(), Required: p.Value.Required,
					IsPointer: p.Value.In == "query" && !p.Value.Required, Type: oapiType(s.OAPISchema), Format: s.OAPISchema.Format,
				})
			}
			var err error
			if rb := op.RequestBody; rb != nil && rb.Value.Content.Get("application/json") != nil {
				if o.Body, err = walk(rb.Value.Content.Get("application/json").Schema, "", ""); err != nil {
					return nil, err
				}
			}
			for code, r := range op.Responses.Map() {
				if mt := r.Value.Content.Get("application/json"); strings.HasPrefix(code, "2") && mt != nil {
					if o.Responses[code], err = walk(mt.Schema, "", ""); err != nil {
						return nil, err
					}
				}
			}
			return o, nil
		}
	}
	return nil, fmt.Errorf("operation %q not found", opID)
}

func walk(ref *openapi3.SchemaRef, jsonPath, goPath string) ([]Field, error) {
	s, err := codegen.GenerateGoSchema(ref, nil)
	if err != nil {
		return nil, fmt.Errorf("walk schema at %s: %w", jsonPath, err)
	}
	return children(s, jsonPath, goPath, refName(ref), branch{})
}

// branch is the oneOf branch that holds a field. Its zero value means the field is outside a branch.
type branch struct {
	Key    string // $ref name of the branch, or its index when the branch is inline
	Type   string // Go type of the branch, e.g. ServerStorageDevicesStorageDevice1
	Action string // const of the branch action property, e.g. clone. Empty when the branch has none
}

// expand turns a $ref schema, which carries only its type name, into the
// schema of its target. allOf is merged here by codegen.MergeSchemas.
func expand(s codegen.Schema) (codegen.Schema, error) {
	o := s.OAPISchema
	if len(s.Properties) > 0 || s.ArrayType != nil || len(s.UnionElements) > 0 || o == nil ||
		(len(o.Properties) == 0 && len(o.AllOf) == 0 && len(o.OneOf) == 0 && len(o.AnyOf) == 0 && o.Items == nil) {
		return s, nil
	}
	// An allOf with one $ref and no own properties keeps only the ref's type name. Expand the target.
	if len(o.AllOf) == 1 && len(o.Properties) == 0 && o.AllOf[0].Value != nil {
		o = o.AllOf[0].Value
	}
	gs, err := codegen.GenerateGoSchema(openapi3.NewSchemaRef("", o), nil)
	if err != nil {
		return codegen.Schema{}, fmt.Errorf("expand schema: %w", err)
	}
	return gs, nil
}

func kind(s codegen.Schema) string {
	switch {
	case len(s.UnionElements) > 0:
		return Union
	case s.ArrayType != nil:
		return Array
	case len(s.Properties) > 0:
		return Object
	case s.OAPISchema != nil && s.OAPISchema.AdditionalProperties.Schema != nil:
		return Map
	}
	return Scalar
}

// children returns the fields under a schema. name is the spec schema name that prefixes
// the Go names of inline oneOf branches, e.g. serverStorageDevices.storage_device.
func children(s codegen.Schema, jsonPath, goPath, name string, b branch) ([]Field, error) {
	s, err := expand(s)
	if err != nil {
		return nil, err
	}
	switch kind(s) {
	case Array:
		return children(*s.ArrayType, jsonPath+"[]", goPath+"[i]", name, b)
	case Object, Union:
		out, err := properties(s, jsonPath, goPath, name, b)
		if err != nil || kind(s) == Object {
			return out, err
		}
		// A union keeps its item-level properties. Each oneOf branch adds its own fields.
		for i, bref := range s.OAPISchema.OneOf {
			bs, err := codegen.GenerateGoSchema(bref, nil)
			if err != nil {
				return nil, fmt.Errorf("oneOf branch %d: %w", i, err)
			}
			bb := branch{Key: refName(bref), Type: refName(bref)}
			if bb.Key == "" {
				bb.Key, bb.Type = strconv.Itoa(i), GoTypeName(name+"."+strconv.Itoa(i))
			}
			if bref.Value != nil {
				if a := bref.Value.Properties["action"]; a != nil && a.Value != nil {
					bb.Action, _ = a.Value.Const.(string)
				}
			}
			sub, err := children(bs, jsonPath, goPath, name, bb)
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		}
		return out, nil
	}
	return nil, nil
}

// GoTypeName returns the Go type that oapi-codegen gives a schema name, e.g.
// ServerStorageDevicesStorageDevice1 for serverStorageDevices.storage_device.1.
func GoTypeName(name string) string {
	return codegen.SchemaNameToTypeName(name)
}

// properties returns the fields of each property of an object or union, and their children.
func properties(s codegen.Schema, jsonPath, goPath, name string, b branch) ([]Field, error) {
	var out []Field
	for _, p := range s.Properties {
		ps, err := expand(p.Schema)
		if err != nil {
			return nil, err
		}
		f := Field{
			JSONPath: strings.TrimPrefix(jsonPath+"."+p.JsonFieldName, "."),
			GoPath:   goPath + "." + p.GoFieldName(),
			Kind:     kind(ps), IsPointer: p.IsPointer(), Nullable: p.Nullable, Required: p.Required, ReadOnly: p.ReadOnly, Description: p.Description,
			Ref: refName(s.OAPISchema.Properties[p.JsonFieldName]), Variant: b.Key, VariantType: b.Type, VariantAction: b.Action,
		}
		if r := s.OAPISchema.Properties[p.JsonFieldName]; r != nil {
			f.Terraform = r.Extensions[TerraformKey]
		}
		if f.Kind == Array && ps.ArrayType != nil {
			f.Items = oapiType(ps.ArrayType.OAPISchema)
			f.MaxItems = ps.OAPISchema.MaxItems
			f.UniqueItems = ps.OAPISchema.UniqueItems
		}
		if f.Kind == Map {
			f.Items = oapiType(ps.OAPISchema.AdditionalProperties.Schema.Value)
		}
		if f.Kind == Scalar || f.Kind == Union {
			f.GoType, f.Type, f.Format = p.Schema.TypeDecl(), oapiType(ps.OAPISchema), ps.OAPISchema.Format
			f.Codec, f.ReadCodec = ExtString(ps.OAPISchema, "x-codec"), ExtString(ps.OAPISchema, "x-read-codec")
			f.Enum = stringEnum(ps.OAPISchema, s.OAPISchema.Properties[p.JsonFieldName])
			if f.Type == "string" {
				f.Pattern, f.MinLength, f.MaxLength = ps.OAPISchema.Pattern, ps.OAPISchema.MinLength, ps.OAPISchema.MaxLength
			}
			// expand drops the format of an allOf wrapper around one $ref. The wrapper's format wins.
			if r := s.OAPISchema.Properties[p.JsonFieldName]; r != nil && r.Value != nil && r.Value.Format != "" {
				f.Format = r.Value.Format
			}
		}
		out = append(out, f)
		childName := name + "." + p.JsonFieldName
		if ref := refName(s.OAPISchema.Properties[p.JsonFieldName]); ref != "" {
			childName = ref
		}
		sub, err := children(ps, f.JSONPath, f.GoPath, childName, b)
		if err != nil {
			return nil, err
		}
		out = append(out, sub...)
	}
	return out, nil
}

// stringEnum is the enum of a string schema. It is nil when a value is not a
// string, or when the property is an allOf wrapper: expand drops its enum.
func stringEnum(s *openapi3.Schema, prop *openapi3.SchemaRef) []string {
	if oapiType(s) != "string" || (prop != nil && prop.Value != nil && len(prop.Value.AllOf) > 0) {
		return nil
	}
	out := make([]string, 0, len(s.Enum))
	for _, v := range s.Enum {
		str, ok := v.(string)
		if !ok {
			return nil
		}
		out = append(out, str)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func oapiType(s *openapi3.Schema) string {
	for _, t := range s.Type.Slice() {
		if t != "null" {
			return t
		}
	}
	return ""
}

func refName(r *openapi3.SchemaRef) string {
	if r == nil {
		return ""
	}
	return r.Ref[strings.LastIndex(r.Ref, "/")+1:]
}
