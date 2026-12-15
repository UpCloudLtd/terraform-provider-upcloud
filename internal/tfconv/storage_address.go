package tfconv

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SetStorageAddress sets a storage device address from its bus and position: ide and 0:0 give ide:0:0.
// A null or empty bus sends nothing.
func SetStorageAddress[T ~string](dst *T, bus, position types.String) {
	if !Known(bus) || bus.ValueString() == "" {
		return
	}
	*dst = T(joinStorageAddress(bus.ValueString(), position.ValueString()))
}

// SetStorageAddressPointer is SetStorageAddress for a pointer field of the request.
func SetStorageAddressPointer[T ~string](dst **T, bus, position types.String) {
	if !Known(bus) || bus.ValueString() == "" {
		return
	}
	x := T(joinStorageAddress(bus.ValueString(), position.ValueString()))
	*dst = &x
}

// StorageBus returns the bus of a storage address, the part before the first colon: ide:0:0 gives ide.
// A null address gives a null bus.
func StorageBus[T ~string](v *T) types.String {
	if v == nil {
		return types.StringNull()
	}
	bus, _, _ := strings.Cut(string(*v), ":")
	return types.StringValue(bus)
}

// StoragePosition returns the position of a storage address, the part after the first colon: ide:0:0
// gives 0:0. An address without a colon has an empty position.
func StoragePosition[T ~string](v *T) types.String {
	if v == nil {
		return types.StringNull()
	}
	_, pos, _ := strings.Cut(string(*v), ":")
	return types.StringValue(pos)
}

// joinStorageAddress builds an address from a bus and a position. An empty position gives the bus alone.
func joinStorageAddress(bus, position string) string {
	if position == "" {
		return bus
	}
	return bus + ":" + position
}
