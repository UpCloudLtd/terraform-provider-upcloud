package containerregistry

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/tfconv"
)

const (
	peeringDeletePoll    = 5 * time.Second
	peeringDeleteTimeout = time.Hour
)

func checkNetworkPeeringAccessMode(ctx context.Context, c *upcloud.ClientWithResponses, m *ContainerRegistryNetworkPeeringModel, diags *diag.Diagnostics) {
	registry := tfconv.ParseUUID(m.RegistryId, diags)
	if diags.HasError() {
		return
	}
	r, err := c.GetContainerRegistryWithResponse(ctx, registry)
	if err != nil {
		diags.AddError("Unable to read container registry before creating network peering", err.Error())
		return
	}
	if r.StatusCode() == http.StatusNotFound {
		diags.AddError("Container registry not found", "container registry "+registry.String()+" does not exist")
		return
	}
	if r.JSON200 == nil {
		diags.AddError("Unable to read container registry before creating network peering", fmt.Sprintf("HTTP %d: %s", r.StatusCode(), r.Body))
		return
	}
	mode := r.JSON200.AccessMode
	if mode == nil || (*mode != upcloud.ContainerRegistryAccessModeDual && *mode != upcloud.ContainerRegistryAccessModePrivate) {
		actual := "unset"
		if mode != nil {
			actual = string(*mode)
		}
		diags.AddError(
			"Cannot create container registry network peering",
			fmt.Sprintf("container registry %s has access_mode %q; set it to \"dual\" or \"private\" before creating a network peering", registry, actual),
		)
	}
}

func waitForNetworkPeeringDeleted(ctx context.Context, c *upcloud.ClientWithResponses, m *ContainerRegistryNetworkPeeringModel, diags *diag.Diagnostics) {
	waitForNetworkPeeringDeletedWithTiming(ctx, c, m, diags, peeringDeletePoll, peeringDeleteTimeout)
}

func waitForNetworkPeeringDeletedWithTiming(ctx context.Context, c *upcloud.ClientWithResponses, m *ContainerRegistryNetworkPeeringModel, diags *diag.Diagnostics, poll, timeout time.Duration) {
	registry, peering := tfconv.SplitID(m.Id, diags)
	registryID := tfconv.ParseUUID(registry, diags)
	peeringID := tfconv.ParseUUID(peering, diags)
	if diags.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		r, err := c.ListContainerRegistryNetworkPeeringsWithResponse(ctx, registryID)
		if err != nil {
			diags.AddError("Unable to verify container registry network peering deletion", err.Error())
			return
		}
		if r.StatusCode() < 200 || r.StatusCode() > 299 || r.JSON200 == nil {
			diags.AddError(
				"Unable to verify container registry network peering deletion",
				fmt.Sprintf("HTTP %d: %s", r.StatusCode(), r.Body),
			)
			return
		}
		found := false
		for i := range r.JSON200.Peerings {
			if r.JSON200.Peerings[i].Uuid == peeringID {
				found = true
				break
			}
		}
		if !found {
			return
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			diags.AddError("Timed out waiting for container registry network peering deletion", ctx.Err().Error())
			return
		case <-timer.C:
		}
	}
}
