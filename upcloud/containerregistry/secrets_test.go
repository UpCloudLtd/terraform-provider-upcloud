package containerregistrytests

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
)

// noSecret fails when a plan or state JSON holds one of its secrets.
// internal/service/containerregistry has the same check for its mocked tests.
type noSecret []string

func (n *noSecret) check(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	for _, s := range *n {
		if strings.Contains(string(b), s) {
			return fmt.Errorf("found secret %q", s)
		}
	}
	return nil
}

func (n *noSecret) CheckState(_ context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	resp.Error = n.check(req.State)
}

// CheckPlan skips the configuration part of the plan: it holds the literal HCL values, as the
// .tf files do. The planned values, the changes and the prior state must not.
func (n *noSecret) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	p := *req.Plan
	p.Config = nil
	resp.Error = n.check(p)
}
