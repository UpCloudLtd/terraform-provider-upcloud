package tfconv

import (
	"context"
	"net"
	"net/netip"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// StringCheck is a named string check of the validators option.
type StringCheck int

const (
	// CIDR accepts an IPv4 or IPv6 CIDR, as validation.IsCIDR in v5.49.1.
	CIDR StringCheck = iota
	// Nexthop accepts an IPv4 or IPv6 address, or no-nexthop, as the v5.49.1 router.
	Nexthop
	// IPOrEmpty accepts an IPv4 or IPv6 address, or an empty string.
	IPOrEmpty
	// PortOrEmpty accepts a port from 1 to 65535, or an empty string.
	PortOrEmpty
)

// ValidString returns the validators of checks, in order. A check is a StringCheck or a
// validator from OneOf or Length.
func ValidString(checks ...validator.String) []validator.String { return checks }

// OneOf accepts one of values, as stringvalidator.OneOf.
func OneOf(values ...string) validator.String { return stringvalidator.OneOf(values...) }

// Length accepts from lo to hi bytes, as stringvalidator.LengthBetween counts them.
func Length(lo, hi int) validator.String { return stringvalidator.LengthBetween(lo, hi) }

// LengthAtLeast accepts lo bytes or more.
func LengthAtLeast(lo int) validator.String { return stringvalidator.LengthAtLeast(lo) }

// Pattern accepts a string that matches the regular expression re of the spec.
func Pattern(re string) validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(re), "must match "+re)
}

// Valid reports whether s passes the check.
func (c StringCheck) Valid(s string) bool {
	switch c {
	case CIDR:
		_, _, err := net.ParseCIDR(s)
		return err == nil
	case Nexthop:
		return s == "no-nexthop" || net.ParseIP(s) != nil
	case IPOrEmpty:
		_, err := netip.ParseAddr(s)
		return s == "" || err == nil
	case PortOrEmpty:
		p, err := strconv.Atoi(s)
		return s == "" || (err == nil && p >= 1 && p <= 65535)
	}
	return false
}

func (c StringCheck) Description(context.Context) string {
	switch c {
	case CIDR:
		return "must be a valid CIDR"
	case Nexthop:
		return "must be an IPv4 or IPv6 address, or no-nexthop"
	case IPOrEmpty:
		return "must be an IPv4 or IPv6 address, or empty"
	case PortOrEmpty:
		return "must be a port from 1 to 65535, or empty"
	}
	return "must be a valid CIDR"
}

func (c StringCheck) MarkdownDescription(ctx context.Context) string { return c.Description(ctx) }

func (c StringCheck) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if Known(req.ConfigValue) && !c.Valid(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", req.ConfigValue.ValueString()+" "+c.Description(ctx))
	}
}
