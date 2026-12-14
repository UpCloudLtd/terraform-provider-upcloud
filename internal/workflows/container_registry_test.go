package workflows_test

import (
	"context"
	"testing"
	"time"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/workflows"
)

// TestRegistryWaitsOnStopped checks that registryRunning ends at once on stopped, with a hint,
// and that registryStarting waits through stopped until running.
func TestRegistryWaitsOnStopped(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		wf     func(context.Context, workflows.Env, map[string]any) (workflows.Outcome, error)
		states []string
		ok     bool
	}{
		{"running ends on stopped", workflows.RegistryRunning, []string{"stopped"}, false},
		{"starting waits through stopped", workflows.RegistryStarting, []string{"stopped", "stopped", "running"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			env := workflows.Env{
				Call: func(context.Context, workflows.Request) (workflows.Response, error) {
					calls++
					return workflows.Response{Status: 200, Body: map[string]any{"operational_state": tc.states[calls-1]}}, nil
				},
				Sleep: func(context.Context, time.Duration) error { return nil },
			}
			out, err := tc.wf(t.Context(), env, map[string]any{"uuid": "r"})
			if err != nil || out.Success != tc.ok || calls != len(tc.states) {
				t.Fatalf("success %v after %d calls (err %v), want %v after %d", out.Success, calls, err, tc.ok, len(tc.states))
			}
			if !tc.ok && out.Hint == "" {
				t.Fatal("a stopped registry needs the configured_status hint")
			}
		})
	}
}
