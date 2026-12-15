package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestValidatorArgs checks the Go expression of each check and the errors of bad parameters.
func TestValidatorArgs(t *testing.T) {
	t.Parallel()
	ptr := func(n int) *int { return &n }
	for _, tc := range []struct {
		name string
		in   []ValidatorConfig
		want string
	}{
		{"ip and port", []ValidatorConfig{{Name: "ip"}, {Name: "port"}}, "tfconv.IPOrEmpty, tfconv.PortOrEmpty"},
		{"one_of", []ValidatorConfig{{Name: "one_of", Values: []string{"accept", "drop"}}}, `tfconv.OneOf("accept", "drop")`},
		{"length", []ValidatorConfig{{Name: "length", Min: ptr(0), Max: ptr(250)}}, "tfconv.Length(0, 250)"},
		{"length min only", []ValidatorConfig{{Name: "length", Min: ptr(8)}}, "tfconv.LengthAtLeast(8)"},
		{"pattern", []ValidatorConfig{{Name: "pattern", Values: []string{`^[a-z]+$`}}}, "tfconv.Pattern(\"^[a-z]+$\")"},
	} {
		got, err := validatorArgs(AttributeConfig{Name: "a", Validators: tc.in}, tfString)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		in   ValidatorConfig
		msg  string
	}{
		{"unknown name", ValidatorConfig{Name: "email"}, "is not a check"},
		{"one_of without values", ValidatorConfig{Name: "one_of"}, "needs values"},
		{"length without min", ValidatorConfig{Name: "length", Max: ptr(3)}, "0 <= min <= max"},
		{"pattern bad regexp", ValidatorConfig{Name: "pattern", Values: []string{"("}}, "validators pattern"},
		{"pattern with bounds", ValidatorConfig{Name: "pattern", Values: []string{"x"}, Min: ptr(1)}, "takes one value"},
		{"length min above max", ValidatorConfig{Name: "length", Min: ptr(5), Max: ptr(1)}, "0 <= min <= max"},
		{"cidr with values", ValidatorConfig{Name: "cidr", Values: []string{"x"}}, "takes no parameters"},
		{"ip with empty values", ValidatorConfig{Name: "ip", Values: []string{}}, "takes no parameters"},
		{"one_of with min", ValidatorConfig{Name: "one_of", Values: []string{"x"}, Min: ptr(0)}, "takes values, not min or max"},
		{"length with values", ValidatorConfig{Name: "length", Values: []string{"x"}, Min: ptr(0), Max: ptr(1)}, "takes min and max"},
	} {
		if _, err := validatorArgs(AttributeConfig{Name: "a", Validators: []ValidatorConfig{tc.in}}, tfString); err == nil || !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("%s: error %v, want %q", tc.name, err, tc.msg)
		}
	}
}

// TestValidatorConfigYAMLErrors checks that unknown keys and fractional bounds fail to parse.
func TestValidatorConfigYAMLErrors(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"{name: ip, typo: true}", "{name: length, min: -0.5, max: 2}", "{name: length, min: 0, max: x}", "{name: cidr, name: ip}"} {
		var v ValidatorConfig
		if err := yaml.Unmarshal([]byte(src), &v); err == nil {
			t.Errorf("%s: parsed as %+v", src, v)
		}
	}
}

// TestValidatorConfigYAML checks that a check reads as a plain name or as a mapping with parameters.
func TestValidatorConfigYAML(t *testing.T) {
	t.Parallel()
	var got struct {
		Validators []ValidatorConfig `yaml:"validators"`
	}
	src := "validators:\n  - cidr\n  - {name: one_of, values: [accept, drop]}\n  - {name: length, min: 0, max: 250}\n"
	if err := yaml.Unmarshal([]byte(src), &got); err != nil {
		t.Fatal(err)
	}
	v := got.Validators
	if len(v) != 3 || v[0].Name != "cidr" || v[1].Name != "one_of" || len(v[1].Values) != 2 || v[2].Max == nil || *v[2].Max != 250 {
		t.Fatalf("parsed %+v", v)
	}
}
