package codegen

import (
	"fmt"
	"maps"
	"slices"

	"github.com/getkin/kin-openapi/openapi3"
	"go.yaml.in/yaml/v3"
)

// This file is the API of generator extensions. The core generator handles the attributes of
// an easy resource. An extension, such as serverext, adds Go glue for the collection option.
// The core does not import an extension. cmd/tfgen registers it.

// CollectionGlue returns the Go source of the glue of the collection attribute a.
type CollectionGlue func(doc *openapi3.T, config ResourceConfig, a AttributeConfig) (string, error)

var collectionGlue CollectionGlue //nolint:gochecknoglobals // set once by cmd/tfgen before it generates

// RegisterCollectionGlue sets the generator of collection glue. Resolve fails on a
// collection attribute when no generator is registered.
func RegisterCollectionGlue(g CollectionGlue) { collectionGlue = g }

// Names that extensions share with the core generator.
const (
	OAPIString          = oapiString
	OAPIInt32           = oapiInt32
	FormatUUID          = formatUUID
	PointerSuffix       = ptrSuffix
	TFBool              = tfBool
	TFInt64             = tfInt64
	CodecStorageAddress = codecStorageAddress
	ReadTail            = readTail
)

// ReplaceHook decides the replace plan modifier of a top-level attribute, given its extension keys.
// top is false for a child of a block. createOnly says that the create body alone has the attribute.
// The hook returns an error when its key does not fit the attribute.
type ReplaceHook func(ext map[string]yaml.Node, top, createOnly bool) (replace bool, err error)

// ExtKey is one extension key. Check accepts or rejects its value. Replace, when set, decides the replace
// plan modifier of an attribute that has the key. A nil Check accepts every value.
type ExtKey struct {
	Check   func(v yaml.Node) error
	Replace ReplaceHook
}

// extKeys are the attribute keys of the registered extensions. The core keeps them in
// AttributeConfig.Ext and parses none of them.
var extKeys = map[string]ExtKey{} //nolint:gochecknoglobals // set once by cmd/tfgen before it generates

// RegisterExtKeys allows attribute keys that an extension parses. Resolve fails on any other unknown key,
// and on a value that its check rejects.
func RegisterExtKeys(keys map[string]ExtKey) {
	maps.Copy(extKeys, keys)
}

// applyReplaceHooks runs the replace hooks of the keys in ext, in key order. ran reports whether a hook ran.
func applyReplaceHooks(ext map[string]yaml.Node, top, createOnly bool) (replace, ran bool, err error) {
	for _, k := range slices.Sorted(maps.Keys(ext)) {
		h := extKeys[k].Replace
		if h == nil {
			continue
		}
		r, err := h(ext, top, createOnly)
		if err != nil {
			return false, false, fmt.Errorf("%s: %w", k, err)
		}
		replace, ran = r, true
	}
	return replace, ran, nil
}

// DecodeExt decodes the value of an extension key into out. Unknown fields fail, as in the core.
func DecodeExt(v yaml.Node, out any) error { return decodeStrict(&v, out) }

// canonicalExt returns ext with each value replaced by its canonical YAML text. The text has no
// source positions and sorted map keys, so equal values compare equal.
func canonicalExt(ext map[string]yaml.Node) map[string]yaml.Node {
	if len(ext) == 0 {
		return nil
	}
	out := make(map[string]yaml.Node, len(ext))
	for k, n := range ext {
		var v any
		if err := n.Decode(&v); err != nil {
			out[k] = n
			continue
		}
		text, err := yaml.Marshal(v)
		if err != nil {
			out[k] = n
			continue
		}
		out[k] = yaml.Node{Kind: yaml.ScalarNode, Value: string(text)}
	}
	return out
}

// checkExtNames fails on an attribute key that neither the core nor a registered extension knows,
// and on a value that the check of its extension rejects.
func checkExtNames(ext map[string]yaml.Node) error {
	for _, k := range slices.Sorted(maps.Keys(ext)) {
		key, ok := extKeys[k]
		if !ok {
			return fmt.Errorf("unknown key %q", k)
		}
		if key.Check == nil {
			continue
		}
		if err := key.Check(ext[k]); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

// checkExtKeys fails on an attribute key that neither the core nor a registered extension knows.
func checkExtKeys(attrs []AttributeConfig) error {
	for _, a := range attrs {
		if err := checkExtNames(a.Ext); err != nil {
			return fmt.Errorf("%s: %w", a.Name, err)
		}
		if err := checkExtKeys(a.Attributes); err != nil {
			return err
		}
	}
	return nil
}
