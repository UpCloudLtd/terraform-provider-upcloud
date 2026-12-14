package codegen //nolint:testpackage // Tests inspect compiler internals.

import "testing"

// TestInferWriteOnly checks the rename and the flags of a write-only entry, and the rejected combinations.
func TestInferWriteOnly(t *testing.T) {
	t.Parallel()
	entry := func(cfg AttributeConfig, parent string) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: cfg, Parent: parent}}
	}
	noState := func(cfg AttributeConfig) *anchoredEntry {
		return &anchoredEntry{attributeEntry: attributeEntry{AttributeConfig: cfg, NoState: true}}
	}
	for _, c := range []struct {
		name    string
		e       *anchoredEntry
		wantErr bool
		wantWo  bool
	}{
		{"plain", entry(AttributeConfig{Name: "secret", WriteOnly: true}, ""), false, true},
		{"not write-only", entry(AttributeConfig{Name: "name"}, ""), false, false},
		{"computed", entry(AttributeConfig{Name: "secret", WriteOnly: true, Computed: true}, ""), true, false},
		{"child", entry(AttributeConfig{Name: "secret", WriteOnly: true}, "p"), true, false},
		{"block", entry(AttributeConfig{Name: "secret", WriteOnly: true, Block: "list"}, ""), true, false},
		{"attributes", entry(AttributeConfig{Name: "secret", WriteOnly: true, Attributes: []AttributeConfig{{Name: "x"}}}, ""), true, false},
		{"codec", entry(AttributeConfig{Name: "secret", WriteOnly: true, Codec: "labels"}, ""), true, false},
		{"default", entry(AttributeConfig{Name: "secret", WriteOnly: true, Default: new("x")}, ""), true, false},
		{"no_state", noState(AttributeConfig{Name: "secret", WriteOnly: true}), true, false},
	} {
		err := inferWriteOnly([]*anchoredEntry{c.e})
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err %v, want error %v", c.name, err, c.wantErr)
			continue
		}
		if !c.wantWo && !c.wantErr && (c.e.Name != "name" || c.e.CreateOnly || c.e.Sensitive) {
			t.Errorf("%s: entry changed to %q", c.name, c.e.Name)
		}
		if c.wantWo && (c.e.Name != "secret_wo" || !c.e.CreateOnly || !c.e.Sensitive) {
			t.Errorf("%s: got name %q create_only %v sensitive %v", c.name, c.e.Name, c.e.CreateOnly, c.e.Sensitive)
		}
	}
}
