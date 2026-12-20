package gcpproject

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
)

var (
	// A Cloud Monitoring service is the domain at the start of a metric type:
	// compute.googleapis.com, kubernetes.io. The server checks the same rule.
	gcpServicePattern = regexp.MustCompile(
		`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`,
	)

	// oodleMetricNamePattern is the form of a pattern that can match an Oodle
	// GCP metric name. Oodle names have only letters, digits and `_`, and
	// start with gcp_. The server also checks that a pattern agrees with the
	// prefix of its service, for example gcp_gce_, because it owns the naming
	// rules.
	oodleMetricNamePattern = regexp.MustCompile(`^(?i:gcp_|[*?])[A-Za-z0-9_*?]*$`)
)

type metricNameFilterModel struct {
	Service     types.String `tfsdk:"service"`
	IncludeOnly types.List   `tfsdk:"include_only"`
	ExcludeOnly types.List   `tfsdk:"exclude_only"`
}

var metricNameFilterAttrTypes = map[string]attr.Type{
	"service":      types.StringType,
	"include_only": types.ListType{ElemType: types.StringType},
	"exclude_only": types.ListType{ElemType: types.StringType},
}

var metricNameFilterObjectType = types.ObjectType{AttrTypes: metricNameFilterAttrTypes}

// servicesFromClient always returns a known list, empty when the server
// returns none, so that `terraform import` and a config with `services = []`
// show no diff.
func servicesFromClient(services *[]string, diags *diag.Diagnostics) types.List {
	// A nil slice would give a null list, so start from an empty one.
	values := []string{}
	if services != nil {
		values = append(values, *services...)
	}
	list, d := types.ListValueFrom(context.Background(), types.StringType, values)
	diags.Append(d...)
	return list
}

// metricNameFiltersFromClient always returns a known list, for the same
// reason as servicesFromClient.
func metricNameFiltersFromClient(
	filters *[]clientmodels.GcpMetricNameFilter,
	diags *diag.Diagnostics,
) types.List {
	values := []attr.Value{}
	if filters != nil {
		for _, filter := range *filters {
			obj, d := types.ObjectValue(metricNameFilterAttrTypes, map[string]attr.Value{
				"service":      types.StringValue(filter.Service),
				"include_only": stringListOrNull(filter.IncludeOnly, diags),
				"exclude_only": stringListOrNull(filter.ExcludeOnly, diags),
			})
			diags.Append(d...)
			values = append(values, obj)
		}
	}
	list, d := types.ListValue(metricNameFilterObjectType, values)
	diags.Append(d...)
	return list
}

// stringListOrNull returns null for an empty list, because a filter sets only
// one of include_only and exclude_only and the other one is null in config.
func stringListOrNull(values []string, diags *diag.Diagnostics) types.List {
	if len(values) == 0 {
		return types.ListNull(types.StringType)
	}
	list, d := types.ListValueFrom(context.Background(), types.StringType, values)
	diags.Append(d...)
	return list
}

// servicesToClient returns nil when the value is null or unknown, so that the
// server keeps the stored services. A known empty list collects from every
// service.
func servicesToClient(ctx context.Context, list types.List) (*[]string, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	services := []string{}
	if d := list.ElementsAs(ctx, &services, false); d.HasError() {
		return nil, fmt.Errorf("failed to read services: %v", d.Errors())
	}
	return &services, nil
}

// metricNameFiltersToClient returns nil when the value is null or unknown, so
// that the server keeps the stored filters. A known empty list removes them.
func metricNameFiltersToClient(
	ctx context.Context,
	list types.List,
) (*[]clientmodels.GcpMetricNameFilter, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}

	var models []metricNameFilterModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("failed to read metric_name_filters: %v", d.Errors())
	}

	filters := make([]clientmodels.GcpMetricNameFilter, 0, len(models))
	for i, model := range models {
		filter := clientmodels.GcpMetricNameFilter{Service: model.Service.ValueString()}
		var err error
		if filter.IncludeOnly, err = knownStrings(ctx, model.IncludeOnly); err != nil {
			return nil, fmt.Errorf("failed to read metric_name_filters[%d].include_only: %w", i, err)
		}
		if filter.ExcludeOnly, err = knownStrings(ctx, model.ExcludeOnly); err != nil {
			return nil, fmt.Errorf("failed to read metric_name_filters[%d].exclude_only: %w", i, err)
		}
		filters = append(filters, filter)
	}
	return &filters, nil
}

func knownStrings(ctx context.Context, list types.List) ([]string, error) {
	if list.IsNull() || list.IsUnknown() || len(list.Elements()) == 0 {
		return nil, nil
	}
	var values []string
	if d := list.ElementsAs(ctx, &values, false); d.HasError() {
		return nil, fmt.Errorf("%v", d.Errors())
	}
	return values, nil
}

// knownServices returns the configured services, or nil when they are null,
// empty (every service) or not known yet. A filter may then name any service.
func knownServices(list types.List) map[string]struct{} {
	if list.IsNull() || list.IsUnknown() || len(list.Elements()) == 0 {
		return nil
	}
	selected := make(map[string]struct{}, len(list.Elements()))
	for _, element := range list.Elements() {
		service, ok := element.(types.String)
		if !ok || service.IsUnknown() || service.IsNull() {
			return nil
		}
		selected[service.ValueString()] = struct{}{}
	}
	return selected
}

// validateMetricSelection repeats the server's checks at plan time. Values
// that are not known yet are skipped, because `for_each` and references are
// not resolved at validate time.
func validateMetricSelection(
	ctx context.Context,
	servicesList types.List,
	filtersList types.List,
	diags *diag.Diagnostics,
) {
	if !servicesList.IsNull() && !servicesList.IsUnknown() {
		seen := make(map[string]struct{}, len(servicesList.Elements()))
		for i, element := range servicesList.Elements() {
			service, ok := element.(types.String)
			if !ok || service.IsUnknown() || service.IsNull() {
				continue
			}
			at := path.Root("services").AtListIndex(i)
			if !gcpServicePattern.MatchString(service.ValueString()) {
				diags.AddAttributeError(at, "Not a Cloud Monitoring service", fmt.Sprintf(
					"%q is not a service. Give the start of its metric types, for example "+
						"compute.googleapis.com or kubernetes.io.",
					service.ValueString(),
				))
			}
			if _, ok := seen[service.ValueString()]; ok {
				diags.AddAttributeError(at, "Duplicate service", fmt.Sprintf(
					"Service %q is listed more than once.", service.ValueString(),
				))
			}
			seen[service.ValueString()] = struct{}{}
		}
	}

	if filtersList.IsNull() || filtersList.IsUnknown() {
		return
	}

	var models []metricNameFilterModel
	if d := filtersList.ElementsAs(ctx, &models, false); d.HasError() {
		diags.Append(d...)
		return
	}

	selected := knownServices(servicesList)
	seen := make(map[string]struct{}, len(models))
	for i, model := range models {
		at := path.Root("metric_name_filters").AtListIndex(i)

		if model.Service.IsNull() {
			diags.AddAttributeError(
				at.AtName("service"),
				"Missing service in metric name filter",
				"Set service, for example \"compute.googleapis.com\".",
			)
		}
		if !model.Service.IsUnknown() && !model.Service.IsNull() {
			service := model.Service.ValueString()
			if !gcpServicePattern.MatchString(service) {
				diags.AddAttributeError(at.AtName("service"), "Not a Cloud Monitoring service", fmt.Sprintf(
					"%q is not a service. Give the start of its metric types, for example compute.googleapis.com.",
					service,
				))
			}
			if _, ok := seen[service]; ok {
				diags.AddAttributeError(at.AtName("service"), "Duplicate metric name filter", fmt.Sprintf(
					"Service %q has more than one filter. Put all its patterns in one filter.",
					service,
				))
			}
			seen[service] = struct{}{}
			// Oodle does not collect from a service outside the selection, so
			// a filter for it does nothing, and the user may think it does.
			if selected != nil {
				if _, ok := selected[service]; !ok {
					diags.AddAttributeError(at.AtName("service"), "Filter on a service that is not collected", fmt.Sprintf(
						"Service %q is not in services. Add it to services, or remove its filter.",
						service,
					))
				}
			}
		}

		if model.IncludeOnly.IsUnknown() || model.ExcludeOnly.IsUnknown() {
			continue
		}
		hasInclude := len(model.IncludeOnly.Elements()) > 0
		hasExclude := len(model.ExcludeOnly.Elements()) > 0
		if hasInclude == hasExclude {
			diags.AddAttributeError(
				at,
				"Invalid metric name filter",
				"Set exactly one of include_only and exclude_only, with at least one pattern.",
			)
		}

		for _, name := range []string{"include_only", "exclude_only"} {
			patterns := model.IncludeOnly
			if name == "exclude_only" {
				patterns = model.ExcludeOnly
			}
			for j, element := range patterns.Elements() {
				pattern, ok := element.(types.String)
				if !ok || pattern.IsUnknown() || pattern.IsNull() {
					continue
				}
				// A Cloud Monitoring metric type never matches an Oodle name,
				// so an include_only list of them would stop all data for the
				// service.
				if !oodleMetricNamePattern.MatchString(pattern.ValueString()) {
					diags.AddAttributeError(
						at.AtName(name).AtListIndex(j),
						"Not an Oodle metric name in metric name filter",
						fmt.Sprintf(
							"Pattern %q cannot match an Oodle metric name. Use the names that Oodle shows, "+
								"which have only letters, digits and _ and start with gcp_, for example "+
								"gcp_gce_instance_cpu_utilization in place of "+
								"compute.googleapis.com/instance/cpu/utilization.",
							pattern.ValueString(),
						),
					)
				}
			}
		}
	}
}
