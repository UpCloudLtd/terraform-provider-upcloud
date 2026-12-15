package containerregistry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// The API answers a registry or peering change with 202 and applies it in the background.
// The waits poll until the change is done.
// shortcut: a fixed 1 hour limit, add a timeouts block if users need another one.
const waitTimeout = time.Hour

var pollInterval = 5 * time.Second //nolint:gochecknoglobals // tests set it to 0

// errNotFound ends a wait for a resource that must exist.
var errNotFound = errors.New("not found")

// poll calls check until check reports done or an error, ctx ends, or waitTimeout passes.
func poll(ctx context.Context, check func(context.Context) (done bool, err error)) error {
	ctx, cancel := context.WithTimeout(ctx, waitTimeout)
	defer cancel()
	for {
		done, err := check(ctx)
		if err != nil || done {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// waitForRegistryRunning waits until the operational state of the registry is running.
// The state failed ends the wait with an error. The state stopped ends it too, unless
// allowStopped is true: a registry that the user starts can still read stopped at first.
func waitForRegistryRunning(ctx context.Context, client *v9.ClientWithResponses, id uuid.UUID, allowStopped bool) (diags diag.Diagnostics) {
	err := poll(ctx, func(ctx context.Context) (bool, error) {
		resp, err := getRegistry(ctx, client, id)
		if err != nil {
			return false, err
		}
		if resp.StatusCode() == http.StatusNotFound {
			return false, fmt.Errorf("container registry %s: %w", id, errNotFound)
		}
		if resp.JSON200 == nil {
			return false, fmt.Errorf("API returned unexpected status %s: %s", resp.Status(), resp.Body)
		}
		state := resp.JSON200.OperationalState
		tflog.Debug(ctx, "waiting for container registry to be running", map[string]any{"uuid": id.String(), "operational_state": state})
		switch {
		case state == v9.ContainerRegistryOperationalStateRunning:
			return true, nil
		case state == v9.ContainerRegistryOperationalStateFailed:
			return false, fmt.Errorf("operational_state is %q", state)
		case state == v9.ContainerRegistryOperationalStateStopped && !allowStopped:
			return false, fmt.Errorf("operational_state is %q: the platform stopped the registry, for example when the account ran out of credit. "+
				"Set configured_status = \"started\" on upcloud_container_registry to start it", state)
		}
		return false, nil
	})
	if err != nil {
		diags.AddError("Error while waiting for container registry to be running", err.Error())
	}
	return diags
}

// waitForRegistryDeleted waits until a read of the registry gives 404.
func waitForRegistryDeleted(ctx context.Context, client *v9.ClientWithResponses, id uuid.UUID) (diags diag.Diagnostics) {
	err := poll(ctx, func(ctx context.Context) (bool, error) {
		resp, err := getRegistry(ctx, client, id)
		if err != nil {
			return false, err
		}
		switch resp.StatusCode() {
		case http.StatusNotFound:
			return true, nil
		case http.StatusOK:
			return false, nil
		}
		return false, fmt.Errorf("API returned unexpected status %s: %s", resp.Status(), resp.Body)
	})
	if err != nil {
		diags.AddError("Error while waiting for container registry to be deleted", err.Error())
	}
	return diags
}

// waitForPeeringActive waits until the status of the network peering is active.
// The status failed ends the wait with an error.
func waitForPeeringActive(ctx context.Context, client *v9.ClientWithResponses, registry, peering uuid.UUID) (diags diag.Diagnostics) {
	err := poll(ctx, func(ctx context.Context) (bool, error) {
		resp, err := retryBusy(ctx,
			func() (*v9.GetContainerRegistryNetworkPeeringResp, error) {
				return client.GetContainerRegistryNetworkPeeringWithResponse(ctx, registry, peering)
			},
			func(resp *v9.GetContainerRegistryNetworkPeeringResp) []byte { return resp.Body },
		)
		if err != nil {
			return false, err
		}
		if resp.StatusCode() == http.StatusNotFound {
			return false, fmt.Errorf("network peering %s: %w", peering, errNotFound)
		}
		if resp.JSON200 == nil {
			return false, fmt.Errorf("API returned unexpected status %s: %s", resp.Status(), resp.Body)
		}
		status := resp.JSON200.Status
		tflog.Debug(ctx, "waiting for network peering to be active", map[string]any{"uuid": peering.String(), "status": status})
		switch status {
		case v9.ContainerRegistryPeeringStatusActive:
			return true, nil
		case v9.ContainerRegistryPeeringStatusFailed:
			msg, _ := resp.JSON200.StatusMessage.Get()
			return false, fmt.Errorf("status is %q: %s", status, msg)
		}
		return false, nil
	})
	if err != nil {
		diags.AddError("Error while waiting for network peering to be active", err.Error())
	}
	return diags
}

// waitForPeeringDeleted waits until a read of the network peering gives 404.
// A 500 polls again: the API answered "Failed to get network peering" during a delete on
// 2026-12-03, and a later read gave no peering.
func waitForPeeringDeleted(ctx context.Context, client *v9.ClientWithResponses, registry, peering uuid.UUID) (diags diag.Diagnostics) {
	err := poll(ctx, func(ctx context.Context) (bool, error) {
		resp, err := retryBusy(ctx,
			func() (*v9.GetContainerRegistryNetworkPeeringResp, error) {
				return client.GetContainerRegistryNetworkPeeringWithResponse(ctx, registry, peering)
			},
			func(resp *v9.GetContainerRegistryNetworkPeeringResp) []byte { return resp.Body },
		)
		if err != nil {
			return false, err
		}
		switch resp.StatusCode() {
		case http.StatusNotFound:
			return true, nil
		case http.StatusOK, http.StatusInternalServerError:
			return false, nil
		}
		return false, fmt.Errorf("API returned unexpected status %s: %s", resp.Status(), resp.Body)
	})
	if err != nil {
		diags.AddError("Error while waiting for network peering to be deleted", err.Error())
	}
	return diags
}
