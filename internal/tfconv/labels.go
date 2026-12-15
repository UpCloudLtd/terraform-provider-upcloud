package tfconv

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// label is the shape of every v9 label type, for example upcloud.ServerLabel.
type label = struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// labelPointers is the label shape of a response whose key and value are optional,
// for example the labels of a container registry.
type labelPointers = struct {
	Key   *string `json:"key,omitempty"`
	Value *string `json:"value,omitempty"`
}

// Label keys use 2 to 32 printable ASCII characters and cannot start with an underscore.
// Label values use at most 255 bytes.
const (
	labelKeyMin, labelKeyMax = 2, 32
	labelValueMax            = 255
)

var labelKey = regexp.MustCompile("^[ -^`-~]+[ -~]*$")

// SetLabels writes a labels map as the v9 label list, sorted by key so the request is stable.
func SetLabels[T ~label](ctx context.Context, v types.Map, dst *[]T, diags *diag.Diagnostics) {
	var m map[string]string
	diags.Append(v.ElementsAs(ctx, &m, false)...)
	*dst = make([]T, 0, len(m)) // an empty list is sent as [], so the API clears the labels
	for _, k := range slices.Sorted(maps.Keys(m)) {
		*dst = append(*dst, T(label{Key: k, Value: m[k]}))
	}
}

// LabelsFrom reads user labels and excludes system labels, whose keys start with an underscore.
func LabelsFrom[T ~label](l []T) types.Map {
	return labelsWhere(l, func(k string) bool { return !isSystem(k) })
}

// LabelsFromPointers reads user labels with optional keys and values. It skips an element without a key.
// A missing value is "".
func LabelsFromPointers[T ~labelPointers](l []T) types.Map {
	out := make([]label, 0, len(l))
	for _, e := range l {
		if x := labelPointers(e); x.Key != nil {
			out = append(out, label{Key: *x.Key, Value: deref(x.Value)})
		}
	}
	return LabelsFrom(out)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// SystemLabelsFrom reads the system labels, whose keys start with an underscore.
func SystemLabelsFrom[T ~label](l []T) types.Map { return labelsWhere(l, isSystem) }

func isSystem(key string) bool { return strings.HasPrefix(key, "_") }

func labelsWhere[T ~label](l []T, keep func(key string) bool) types.Map {
	m := map[string]attr.Value{}
	for _, e := range l {
		if x := label(e); keep(x.Key) {
			m[x.Key] = types.StringValue(x.Value)
		}
	}
	return types.MapValueMust(types.StringType, m)
}

// NoLabels is the labels map of a response without labels.
func NoLabels() types.Map { return types.MapValueMust(types.StringType, map[string]attr.Value{}) }

// LabelsPlan plans an empty map for a null config, so removing labels clears them.
func LabelsPlan() []planmodifier.Map {
	return []planmodifier.Map{unconfiguredAsEmpty{}, mapplanmodifier.UseStateForUnknown()}
}

// LabelsValidators checks label keys and values.
func LabelsValidators() []validator.Map {
	return []validator.Map{
		mapvalidator.KeysAre(stringvalidator.LengthBetween(labelKeyMin, labelKeyMax),
			stringvalidator.RegexMatches(labelKey, "must only contain printable ASCII characters and must not start with an underscore")),
		mapvalidator.ValueStringsAre(stringvalidator.LengthBetween(0, labelValueMax)),
	}
}

// LabelRules are the label checks of a spec: the key length, the value length and the
// number of labels. A zero KeyMax, ValueMax or MaxItems has no limit.
type LabelRules struct{ KeyMin, KeyMax, ValueMax, MaxItems int }

// LabelsValidatorsFor checks label keys, values and count by rules.
func LabelsValidatorsFor(rules LabelRules) []validator.Map {
	out := []validator.Map{
		mapvalidator.KeysAre(between(rules.KeyMin, rules.KeyMax)),
		mapvalidator.ValueStringsAre(between(0, rules.ValueMax)),
	}
	if rules.MaxItems > 0 {
		out = append(out, mapvalidator.SizeAtMost(rules.MaxItems))
	}
	return out
}

// between checks a length from lo bytes, and at most hi bytes when hi is not zero.
func between(lo, hi int) validator.String {
	if hi == 0 {
		return stringvalidator.LengthAtLeast(lo)
	}
	return stringvalidator.LengthBetween(lo, hi)
}

type unconfiguredAsEmpty struct{}

func (unconfiguredAsEmpty) Description(context.Context) string {
	return "use empty map, if config is null."
}

func (u unconfiguredAsEmpty) MarkdownDescription(ctx context.Context) string {
	return u.Description(ctx)
}

func (unconfiguredAsEmpty) PlanModifyMap(_ context.Context, req planmodifier.MapRequest, resp *planmodifier.MapResponse) {
	if req.ConfigValue.IsNull() {
		resp.PlanValue = NoLabels()
	}
}
