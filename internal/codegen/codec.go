package codegen

import (
	"fmt"
	"slices"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// Codec is a tfconv helper pair: TF is the Terraform type and Name the helper name.
type Codec struct{ TF, Name string }

// oapiString is the OpenAPI type name of a string.
const oapiString = "string"

const oapiInt32 = "int32"

// formatUUID is the OpenAPI and Arazzo format of a UUID string.
const formatUUID = "uuid"

// formatDateTime is the OpenAPI format of a time, which the SDK reads as a [time.Time].
const formatDateTime = "date-time"

// optionalFlags is the schema flags of an attribute only the user sets.
const optionalFlags = "Optional: true"

// optionalComputed is the schema flags of an attribute the user sets and the API returns.
const optionalComputed = "Optional: true, Computed: true"

// requiredFlags is the schema flags of a required attribute.
const requiredFlags = "Required: true"

// ptrSuffix names the pointer variant of a conv helper.
const ptrSuffix = "Pointer"

// nullableSuffix names the nullable.Nullable variant of a conv helper.
const nullableSuffix = "Nullable"

// Block kinds and read positions of the YAML options.
const (
	blockSet  = "set"
	blockList = "list"
	readTail  = "rest"
)

// codecStringList is the codec name of a list of strings.
const codecStringList = "StringList"

// tfString is the Terraform type name of a string attribute.
const tfString = "String"

// codecLabels is the codec of a list of key and value objects that is a map in Terraform.
const codecLabels = "labels"

// codecTags is the codec of the server tags, a set of strings the provider writes through the tag endpoints.
const codecTags = "tags"

// codecStorageAddress is the codec of a list child whose request value is bus and position joined.
const codecStorageAddress = "storage_address"

// tfBool is the Terraform type name of a bool attribute.
const tfBool = "Bool"

// tfInt64 is the Terraform type name of an integer attribute.
const tfInt64 = "Int64"

// presence says whether an attribute is in the request, the response, or both.
type presence struct{ body, resp bool }

// collection is the Terraform collection of a block: a list or a set.
type collection string

const (
	listColl collection = "list"
	setColl  collection = "set"
)

// codecByName maps an x-codec value in codec.overlay.yaml to its codec.
// shortcut: values are fixed here, add one when an overlay needs a new codec.
func codecByName(name string) (Codec, bool) {
	switch name {
	case "onoff":
		return Codec{tfBool, "OnOff"}, true
	case "yesno":
		return Codec{tfBool, "YesNo"}, true
	case "unionint":
		return Codec{"Int64", "UnionInt"}, true
	}
	return Codec{}, false
}

// codecByType gives the default codec for an OpenAPI scalar type.
func codecByType(typ string) (Codec, bool) {
	switch typ {
	case oapiString:
		return Codec{tfString, tfString}, true
	case "integer":
		return Codec{"Int64", "Int"}, true
	case "boolean":
		return Codec{tfBool, tfBool}, true
	}
	return Codec{}, false
}

// readCodecByName maps an x-read-codec value to the read side codec, used when the read type differs from the create type.
func readCodecByName(name string) (string, bool) {
	if name == "intstring" {
		return "IntString", true
	}
	return "", false
}

// toDiags reports whether a codec's helper takes diagnostics on the request side.
func toDiags(name string) bool {
	switch name {
	case "UnionString", "UnionInt", "UUID":
		return true
	}
	return false
}

// fromDiags reports whether a codec's helper takes diagnostics on the response side.
func fromDiags(name string) bool {
	switch name {
	case "IntString", "UnionString":
		return true
	}
	return false
}

// codecByShape picks a codec from the values a string scalar allows: a yes and
// no or an on and off enum is a Bool. A union is not inferred: an integer or
// string union can allow "" as a string.
func codecByShape(f openapi.Field) (Codec, bool) {
	if f.Kind != openapi.Scalar || f.Type != oapiString {
		return Codec{}, false
	}
	switch enum := slices.Sorted(slices.Values(f.Enum)); {
	case slices.Equal(enum, []string{"no", "yes"}):
		return codecByName("yesno")
	case slices.Equal(enum, []string{"off", "on"}):
		return codecByName("onoff")
	}
	return Codec{}, false
}

// CodecFor picks the codec of f: its x-codec, then a codec by shape, then a default by type.
func CodecFor(f openapi.Field) (Codec, error) {
	if f.Codec != "" {
		if c, ok := codecByName(f.Codec); ok {
			return c, nil
		}
		return Codec{}, fmt.Errorf("%s: unknown SDK codec %q", f.JSONPath, f.Codec)
	}
	if c, ok := codecByShape(f); ok {
		return c, nil
	}
	if f.Kind == openapi.Union {
		// shortcut: other unions map to one string. Object-valued unions need a YAML mapping to From<Variant> methods.
		return Codec{tfString, "UnionString"}, nil
	}
	if f.Format == formatUUID {
		return Codec{tfString, "UUID"}, nil
	}
	if f.Format == formatDateTime {
		// shortcut: read only, tfconv has no SetTime. Add it when a request sends a time.
		return Codec{tfString, "Time"}, nil
	}
	if c, ok := codecByType(f.Type); ok {
		return c, nil
	}
	return Codec{}, fmt.Errorf("%s: no codec for type %q", f.JSONPath, f.Type)
}

// suffixOf names the variant of a conv helper for the Go type of f.
func suffixOf(f openapi.Field) string {
	switch {
	case f.Nullable:
		return nullableSuffix
	case f.IsPointer:
		return ptrSuffix
	}
	return ""
}

// SetCall returns the tfconv call that writes src into dst with the codec name.
func SetCall(codec string, f openapi.Field, dst, src string) string {
	fn := "Set" + codec + suffixOf(f)
	if toDiags(codec) {
		return fmt.Sprintf("tfconv.%s(%s, %s, diags)", fn, dst, src)
	}
	return fmt.Sprintf("tfconv.%s(%s, %s)", fn, dst, src)
}

// fromCall reads resp with the codec c of the attribute. When the read type
// differs from the request type, the read type picks the codec.
func fromCall(c Codec, req, resp openapi.Field, p presence, src string) string {
	inBody := p.body
	name := c.Name
	if inBody && req.Kind == openapi.Union && resp.Kind == openapi.Scalar {
		rc, _ := CodecFor(resp)
		name = rc.Name
	} else if rc, ok := readCodecByName(resp.ReadCodec); ok && inBody {
		name = rc
	}
	fn := name + "From" + suffixOf(resp)
	if fromDiags(name) {
		return fmt.Sprintf("tfconv.%s(%s, diags)", fn, src)
	}
	return fmt.Sprintf("tfconv.%s(%s)", fn, src)
}
