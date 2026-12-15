package containerregistry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func init() { //nolint:gochecknoinits // the waits must not sleep in tests
	pollInterval = 0
}

type reply struct {
	status int
	body   string
}

func TestWaits(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	running := func(allowStopped bool) func(context.Context, *v9.ClientWithResponses) diag.Diagnostics {
		return func(ctx context.Context, c *v9.ClientWithResponses) diag.Diagnostics {
			return waitForRegistryRunning(ctx, c, id, allowStopped)
		}
	}
	registryDeleted := func(ctx context.Context, c *v9.ClientWithResponses) diag.Diagnostics {
		return waitForRegistryDeleted(ctx, c, id)
	}
	peeringActive := func(ctx context.Context, c *v9.ClientWithResponses) diag.Diagnostics {
		return waitForPeeringActive(ctx, c, id, id)
	}
	peeringDeleted := func(ctx context.Context, c *v9.ClientWithResponses) diag.Diagnostics {
		return waitForPeeringDeleted(ctx, c, id, id)
	}
	state := func(s string) reply { return reply{http.StatusOK, `{"operational_state":"` + s + `"}`} }
	peering := func(s string) reply {
		return reply{http.StatusOK, `{"status":"` + s + `","status_message":"no route"}`}
	}

	for _, tc := range []struct {
		name    string
		wait    func(context.Context, *v9.ClientWithResponses) diag.Diagnostics
		replies []reply
		wantErr string
	}{
		{"registry becomes running", running(false), []reply{state("pending"), state("running")}, ""},
		{"registry failed", running(false), []reply{state("failed")}, `operational_state is "failed"`},
		{"registry stopped", running(false), []reply{state("stopped")}, `configured_status = "started"`},
		{"registry stopped while it starts", running(true), []reply{state("stopped"), state("running")}, ""},
		{"registry gone", running(false), []reply{{http.StatusNotFound, "{}"}}, "not found"},
		{"registry deleted", registryDeleted, []reply{state("running"), {http.StatusNotFound, "{}"}}, ""},
		{"registry delete error", registryDeleted, []reply{{http.StatusInternalServerError, "{}"}}, "unexpected status"},
		{"peering becomes active", peeringActive, []reply{peering("pending"), peering("active")}, ""},
		{"peering failed", peeringActive, []reply{peering("failed")}, "no route"},
		{"peering gone", peeringActive, []reply{{http.StatusNotFound, "{}"}}, "not found"},
		{"peering deleted after a 500", peeringDeleted, []reply{peering("deleting"), {http.StatusInternalServerError, "{}"}, {http.StatusNotFound, "{}"}}, ""},
		{"peering delete error", peeringDeleted, []reply{{http.StatusBadRequest, "{}"}}, "unexpected status"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				r := tc.replies[min(calls, len(tc.replies)-1)]
				calls++
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(r.status)
				_, _ = w.Write([]byte(r.body))
			}))
			defer ts.Close()
			c, err := v9.NewClientWithResponses(ts.URL, v9.WithHTTPClient(ts.Client()))
			if err != nil {
				t.Fatal(err)
			}

			diags := tc.wait(context.Background(), c)
			if tc.wantErr == "" {
				if diags.HasError() {
					t.Fatal(diags)
				}
				if calls != len(tc.replies) {
					t.Fatalf("got %d reads, want %d", calls, len(tc.replies))
				}
				return
			}
			if !diags.HasError() || !strings.Contains(diags.Errors()[0].Detail(), tc.wantErr) {
				t.Fatalf("got %v, want an error with %q", diags, tc.wantErr)
			}
		})
	}
}
