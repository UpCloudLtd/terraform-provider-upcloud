package containerregistry

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCheckNetworkPeeringAccessMode(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"dual", "private", "public"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.Method != http.MethodGet || r.URL.Path != "/1.3/container-registry/00000000-0000-4000-8000-000000000001" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"access_mode":%q}`, mode)
			}))
			defer server.Close()
			client, err := upcloud.NewClientWithResponses(server.URL, upcloud.WithHTTPClient(server.Client()))
			if err != nil {
				t.Fatal(err)
			}
			model := ContainerRegistryNetworkPeeringModel{RegistryId: types.StringValue("00000000-0000-4000-8000-000000000001")}
			var diags diag.Diagnostics
			checkNetworkPeeringAccessMode(t.Context(), client, &model, &diags)
			wantError := mode == "public"
			if diags.HasError() != wantError {
				t.Fatalf("diagnostic error %v, want %v: %v", diags.HasError(), wantError, diags)
			}
			if requests != 1 {
				t.Fatalf("made %d preflight requests, want one", requests)
			}
		})
	}
}

func TestWaitForNetworkPeeringDeletedUsesListUntilAbsent(t *testing.T) {
	t.Parallel()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodGet || r.URL.Path != "/1.3/container-registry/00000000-0000-4000-8000-000000000001/networks" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		if requests == 1 {
			_, _ = fmt.Fprint(w, `{"peerings":[{"uuid":"00000000-0000-4000-8000-000000000002"}]}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"peerings":[]}`)
	}))
	defer server.Close()
	client, err := upcloud.NewClientWithResponses(server.URL, upcloud.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	model := ContainerRegistryNetworkPeeringModel{
		Id: types.StringValue("00000000-0000-4000-8000-000000000001/00000000-0000-4000-8000-000000000002"),
	}
	var diags diag.Diagnostics
	waitForNetworkPeeringDeletedWithTiming(t.Context(), client, &model, &diags, time.Millisecond, time.Second)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if requests != 2 {
		t.Fatalf("made %d list requests, want two", requests)
	}
}
