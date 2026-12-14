package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestCheckExtKeys checks that a registered extension key passes and any other unknown key fails.
//
// It does not run in parallel: it writes the registry, which the parallel tests read.
//
//nolint:paralleltest // The registry write must finish before the parallel tests read it.
func TestCheckExtKeys(t *testing.T) {
	RegisterExtKeys(map[string]ExtKey{"test_key": {}})
	node := yaml.Node{Kind: yaml.ScalarNode, Value: "x"}
	if err := checkExtKeys([]AttributeConfig{{Name: "a", Ext: map[string]yaml.Node{"test_key": node}}}); err != nil {
		t.Errorf("registered key: %v", err)
	}
	err := checkExtKeys([]AttributeConfig{{Name: "a", Attributes: []AttributeConfig{{Name: "b", Ext: map[string]yaml.Node{"pah": node}}}}})
	if err == nil || !strings.Contains(err.Error(), `unknown key "pah"`) {
		t.Errorf("unknown key in a child: %v", err)
	}
}
