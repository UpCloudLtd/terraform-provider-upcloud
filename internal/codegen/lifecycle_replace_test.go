package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// testReplace checks update_as_create and delete_empty on the server firewall rules, which replace all rules.
func testReplace(t *testing.T, doc *openapi3.T) {
	t.Helper()
	cfg := ResourceConfig{
		Name: "firewall_rules", Create: "updateFirewallRules", Read: "listFirewallRules", Update: "updateFirewallRules",
		Delete: "updateFirewallRules", Lifecycle: lifecycleDefault, IDFrom: "server_id",
		UpdateAsCreate: true, DeleteEmpty: []string{"firewall_rule"},
		Attributes: []AttributeConfig{
			{Name: "id", ProviderOnly: true, Type: tfString, PlanModifiers: []string{"state"}},
			{Name: "server_id", ProviderOnly: true, Type: tfString, Required: true, Description: "The UUID of the server.", PlanModifiers: []string{"replace"}},
			{Name: "firewall_rule", Path: "firewall_rules.firewall_rule", Block: blockList, Attributes: []AttributeConfig{
				{Name: "action", Path: "action"},
			}},
		},
	}
	got, err := Generate(doc, "firewall_rules", cfg)
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Join(strings.Fields(string(got)), " ") // gofmt aligns the keys, so compare without spaces
	for _, want := range []string{
		"body := BuildReplaceFirewallRulesRequest(ctx, m, diags)",
		`"id": schema.StringAttribute{Computed: true, PlanModifiers: tfconv.PlanString(tfconv.StateForUnknown)}`,
		`"server_id": schema.StringAttribute{Required: true, PlanModifiers: tfconv.PlanString(tfconv.RequiresReplace), Description: "The UUID of the server."}`,
		"m.FirewallRule = tfconv.EmptyList(FirewallRulesFirewallRuleModel{}.AttrTypes())",
		"body := BuildReplaceFirewallRulesRequest(ctx, &m, diags)",
		"UpdateFirewallRulesWithResponse(ctx, p0, body)",
		"uuid := m.ServerId\n\tp0 := tfconv.ParseUUID(uuid, diags)",
		"m.ServerId = uuid",
		"r, err := c.UpdateFirewallRulesWithResponse(ctx, p0, body)\n\tif err != nil {\n\t\tdiags.AddError(\"updateFirewallRules\", err.Error())\n\t\treturn false",
	} {
		if !strings.Contains(src, strings.Join(strings.Fields(want), " ")) {
			t.Errorf("generated code lacks %q", want)
		}
	}
	if strings.Contains(src, "body := BuildUpdateFirewallRulesRequest(") {
		t.Error("update_as_create still builds the update body")
	}
	for _, bad := range []ResourceConfig{
		withReplace(cfg, func(c *ResourceConfig) { c.Update = "listFirewallRules" }),
		withReplace(cfg, func(c *ResourceConfig) { c.DeleteEmpty = []string{"server_id"} }),
		withReplace(cfg, func(c *ResourceConfig) { c.Delete = "listFirewallRules" }),
		withReplace(cfg, func(c *ResourceConfig) {
			block := c.Attributes[2]
			block.Path = "firewall_rules.not_in_request"
			c.Attributes = []AttributeConfig{c.Attributes[0], c.Attributes[1], block}
		}),
	} {
		if _, err := Generate(doc, "firewall_rules", bad); err == nil {
			t.Errorf("want an error for %+v", bad)
		}
	}
}

// withReplace returns a copy of c with change applied. Its attribute slice is shared, which the tests do not change.
func withReplace(c ResourceConfig, change func(*ResourceConfig)) ResourceConfig {
	change(&c)
	return c
}
