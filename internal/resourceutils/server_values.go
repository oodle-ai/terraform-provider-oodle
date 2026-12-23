package resourceutils

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The functions below read a value that the server can write in another
// form, such as text without the spaces around it. When only the form
// differs, they keep the prior value. Without them, Terraform reports an
// inconsistent result after an apply, or plans a change on each run.

// percentTolerance is larger than the rounding of a stored percentage and
// smaller than any difference that a user can mean.
const percentTolerance = 1e-7

// KeepText reads text that the server trims. Empty text becomes null, unless
// the prior value is empty text too.
func KeepText(prior types.String, got string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && strings.TrimSpace(prior.ValueString()) == got {
		return prior
	}
	if got == "" {
		return types.StringNull()
	}

	return types.StringValue(got)
}

// KeepPercent reads a percentage that the server stores as a rounded ratio.
func KeepPercent(prior types.Float64, got *float64) types.Float64 {
	if got == nil {
		return types.Float64Null()
	}
	if !prior.IsNull() && !prior.IsUnknown() && math.Abs(prior.ValueFloat64()-*got) < percentTolerance {
		return prior
	}

	return types.Float64Value(*got)
}

// KeepStringSet reads strings that the server trims, writes in lower case and
// stores one time each. No strings become null, unless the prior value is an
// empty set.
func KeepStringSet(
	ctx context.Context,
	prior types.Set,
	got []string,
	diagnosticsOut *diag.Diagnostics,
) types.Set {
	if !prior.IsNull() && !prior.IsUnknown() {
		var before []string
		if d := prior.ElementsAs(ctx, &before, false); !d.HasError() && sameStrings(before, got) {
			return prior
		}
	}
	if len(got) == 0 {
		return types.SetNull(types.StringType)
	}

	set, d := types.SetValueFrom(ctx, types.StringType, got)
	diagnosticsOut.Append(d...)
	return set
}

func sameStrings(a, b []string) bool {
	left, right := normalized(a), normalized(b)
	if len(left) != len(right) {
		return false
	}
	for value := range left {
		if !right[value] {
			return false
		}
	}

	return true
}

func normalized(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[strings.ToLower(strings.TrimSpace(value))] = true
	}

	return out
}

// StringSetToSlice converts a set of strings to a slice. A null or unknown
// set becomes nil.
func StringSetToSlice(ctx context.Context, set types.Set) ([]string, error) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}

	var values []string
	if d := set.ElementsAs(ctx, &values, false); d.HasError() {
		return nil, fmt.Errorf("failed to read set: %v", d.Errors())
	}

	return values, nil
}
