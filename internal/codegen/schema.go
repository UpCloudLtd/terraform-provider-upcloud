package codegen

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

// scalarExtra returns the default, sensitive, plan modifier and validator parts of a scalar attribute. base holds its
// schema flags, which say whether it is Computed, a default needs that.
func scalarExtra(a AttributeConfig, tf, base string) (string, error) {
	extra := ""
	if a.Default != nil {
		if !strings.Contains(base, "Computed") {
			return "", fmt.Errorf("%s: default needs a Computed attribute", a.Name)
		}
		switch tf {
		case tfBool:
			if *a.Default != "true" && *a.Default != "false" {
				return "", fmt.Errorf("%s: bool default must be true or false, not %q", a.Name, *a.Default)
			}
			extra += fmt.Sprintf(", Default: tfconv.DefaultBool(%s)", *a.Default)
		case tfString:
			extra += fmt.Sprintf(", Default: tfconv.DefaultString(%q)", *a.Default)
		default:
			return "", fmt.Errorf("%s: default is not supported for %s", a.Name, tf)
		}
	}
	if a.Sensitive {
		extra += ", Sensitive: true"
	}
	if len(a.PlanModifiers) > 0 {
		if tf != tfString && tf != tfBool && tf != tfInt64 {
			return "", fmt.Errorf("%s: plan_modifiers is for String, Bool and Int64 attributes, not %s", a.Name, tf)
		}
		args, err := planModArgs(a.Name, a.PlanModifiers)
		if err != nil {
			return "", err
		}
		extra += fmt.Sprintf(", PlanModifiers: tfconv.Plan%s(%s)", tf, args)
	}
	if len(a.Validators) > 0 {
		args, err := validatorArgs(a, tf)
		if err != nil {
			return "", err
		}
		extra += ", Validators: tfconv.ValidString(" + args + ")"
	}
	return extra, nil
}

// validatorArgs maps the validators of a String attribute to Go expressions of the tfconv checks.
func validatorArgs(a AttributeConfig, tf string) (string, error) {
	if tf != tfString {
		return "", fmt.Errorf("%s: validators is for String attributes, not %s", a.Name, tf)
	}
	args := make([]string, 0, len(a.Validators))
	for _, v := range a.Validators {
		arg, err := validatorArg(a.Name, v)
		if err != nil {
			return "", err
		}
		args = append(args, arg)
	}
	return strings.Join(args, ", "), nil
}

// validatorArg returns the Go expression of one check: a tfconv constant or constructor.
// A check rejects the parameters that it does not use.
func validatorArg(attr string, v ValidatorConfig) (string, error) {
	hasValues, hasBounds := v.Values != nil, v.Min != nil || v.Max != nil
	switch v.Name {
	case "cidr", "nexthop", "ip", "port":
		if hasValues || hasBounds {
			return "", fmt.Errorf("%s: validators %s takes no parameters", attr, v.Name)
		}
	case "one_of":
		if hasBounds {
			return "", fmt.Errorf("%s: validators one_of takes values, not min or max", attr)
		}
	case "length":
		if hasValues {
			return "", fmt.Errorf("%s: validators length takes min and max, not values", attr)
		}
	case "pattern":
		if hasBounds || len(v.Values) != 1 {
			return "", fmt.Errorf("%s: validators pattern takes one value, the regular expression", attr)
		}
		if _, err := regexp.Compile(v.Values[0]); err != nil {
			return "", fmt.Errorf("%s: validators pattern: %w", attr, err)
		}
		return "tfconv.Pattern(" + strconv.Quote(v.Values[0]) + ")", nil
	}
	switch v.Name {
	case "cidr":
		return "tfconv.CIDR", nil
	case "nexthop":
		return "tfconv.Nexthop", nil
	case "ip":
		return "tfconv.IPOrEmpty", nil
	case "port":
		return "tfconv.PortOrEmpty", nil
	case "one_of":
		if len(v.Values) == 0 {
			return "", fmt.Errorf("%s: validators one_of needs values", attr)
		}
		quoted := make([]string, len(v.Values))
		for i, s := range v.Values {
			quoted[i] = strconv.Quote(s)
		}
		return "tfconv.OneOf(" + strings.Join(quoted, ", ") + ")", nil
	case "length":
		if v.Min != nil && v.Max == nil && *v.Min >= 0 {
			return fmt.Sprintf("tfconv.LengthAtLeast(%d)", *v.Min), nil
		}
		if v.Min == nil || v.Max == nil || *v.Min < 0 || *v.Max < *v.Min {
			return "", fmt.Errorf("%s: validators length needs 0 <= min <= max, or min only", attr)
		}
		return fmt.Sprintf("tfconv.Length(%d, %d)", *v.Min, *v.Max), nil
	}
	return "", fmt.Errorf("%s: validators %q is not a check", attr, v.Name)
}

// planModArgs maps plan_modifiers names to the conv constants of the same meaning.
func planModArgs(name string, names []string) (string, error) {
	args := make([]string, 0, len(names))
	for _, n := range names {
		switch n {
		case "state":
			args = append(args, "tfconv.StateForUnknown")
		case "nonnull_state":
			args = append(args, "tfconv.NonNullStateForUnknown")
		case "replace":
			args = append(args, "tfconv.RequiresReplace")
		default:
			return "", fmt.Errorf("%s: plan_modifiers %q must be state, nonnull_state or replace", name, n)
		}
	}
	return strings.Join(args, ", "), nil
}

// schemaFlags applies HashiCorp's merge rule: required in the request is
// Required, optional is Optional, also in the response adds Computed, and
// response-only is Computed.
func schemaFlags(body map[string]openapi.Field, prefix, path string, p presence) string {
	inBody, inResp := p.body, p.resp
	switch {
	case !inBody:
		return "Computed: true"
	case requiredChain(body, prefix, path):
		return requiredFlags
	case inResp:
		return optionalComputed
	}
	return optionalFlags
}

// defaultFlags makes an Optional attribute with a default Optional and Computed,
// because a default needs Computed. computed: true is then redundant, unless
// required: true would otherwise win.
func defaultFlags(a AttributeConfig, flags string) (string, error) {
	if a.Default == nil || a.Required || flags != optionalFlags {
		return flags, nil
	}
	if a.Computed {
		return "", fmt.Errorf("%s: a default implies computed, remove it", a.Name)
	}
	return optionalComputed, nil
}

// createDefaultFlags makes a create_default attribute Optional and Computed, because the
// create default fills a value that the request requires. At the top level, inferState then
// adds the state plan modifier, unless no_state or nonnull_state is set. So the value does
// not plan as unknown on updates.
func createDefaultFlags(a AttributeConfig, src openapi.Field, flags string) (string, error) {
	if a.CreateDefault == "" {
		return flags, nil
	}
	if src.Kind != openapi.Scalar || a.NoComputed {
		return "", fmt.Errorf("%s: create_default needs a scalar without no_computed", a.Name)
	}
	return optionalComputed, nil
}

// requiredChain reports whether path and every parent below prefix are required.
func requiredChain(fs map[string]openapi.Field, prefix, path string) bool {
	segs := strings.Split(path, ".")
	for i := range segs {
		if !fs[Join(prefix, strings.Join(segs[:i+1], "."))].Required {
			return false
		}
	}
	return true
}
