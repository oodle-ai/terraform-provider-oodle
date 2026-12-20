package gcpproject

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/rubrikinc/testwell/assert"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
)

func filterList(t *testing.T, filters ...clientmodels.GcpMetricNameFilter) types.List {
	t.Helper()
	diags := &diag.Diagnostics{}
	list := metricNameFiltersFromClient(&filters, diags)
	assert.False(t, diags.HasError())
	return list
}

func serviceList(t *testing.T, services ...string) types.List {
	t.Helper()
	diags := &diag.Diagnostics{}
	list := servicesFromClient(&services, diags)
	assert.False(t, diags.HasError())
	return list
}

// An omitted attribute must not delete a choice made in the Oodle UI: the
// server keeps it only when the field is absent.
func TestMetricSelectionToClientKeepsStoredValues(t *testing.T) {
	ctx := context.Background()
	for name, lists := range map[string][2]types.List{
		"null":    {types.ListNull(types.StringType), types.ListNull(metricNameFilterObjectType)},
		"unknown": {types.ListUnknown(types.StringType), types.ListUnknown(metricNameFilterObjectType)},
	} {
		t.Run(name, func(t *testing.T) {
			services, err := servicesToClient(ctx, lists[0])
			assert.Nil(t, err)
			assert.True(t, services == nil)
			filters, err := metricNameFiltersToClient(ctx, lists[1])
			assert.Nil(t, err)
			assert.True(t, filters == nil)
		})
	}
}

// A known empty list is a change: it collects from every service and removes
// every filter, so it must reach the server as [] and not be left out.
func TestMetricSelectionToClientEmptyListClears(t *testing.T) {
	ctx := context.Background()
	services, err := servicesToClient(ctx, serviceList(t))
	assert.Nil(t, err)
	assert.True(t, services != nil)
	assert.Equal(t, 0, len(*services))

	filters, err := metricNameFiltersToClient(ctx, filterList(t))
	assert.Nil(t, err)
	assert.True(t, filters != nil)
	assert.Equal(t, 0, len(*filters))
}

// A read of a project without a choice gives known empty lists, so that
// import and `services = []` show no diff.
func TestMetricSelectionFromClientGivesKnownEmptyLists(t *testing.T) {
	diags := &diag.Diagnostics{}
	services := servicesFromClient(nil, diags)
	filters := metricNameFiltersFromClient(nil, diags)
	assert.False(t, diags.HasError())
	assert.False(t, services.IsNull())
	assert.False(t, filters.IsNull())
	assert.Equal(t, 0, len(services.Elements()))
	assert.Equal(t, 0, len(filters.Elements()))
}

func TestValidateMetricSelection(t *testing.T) {
	tests := []struct {
		name     string
		services types.List
		filters  types.List
		wantErr  string
	}{
		{
			name:     "nothing set",
			services: types.ListNull(types.StringType),
			filters:  types.ListNull(metricNameFilterObjectType),
		},
		{
			name:     "selected services with filters",
			services: serviceList(t, "compute.googleapis.com", "kubernetes.io"),
			filters: filterList(t,
				clientmodels.GcpMetricNameFilter{Service: "compute.googleapis.com", IncludeOnly: []string{"gcp_gce_instance_cpu_*"}},
				clientmodels.GcpMetricNameFilter{Service: "kubernetes.io", ExcludeOnly: []string{"*_p95"}},
			),
		},
		{
			// With every service collected, a filter may name any service.
			name:     "filter with every service collected",
			services: serviceList(t),
			filters: filterList(t,
				clientmodels.GcpMetricNameFilter{Service: "pubsub.googleapis.com", ExcludeOnly: []string{"gcp_pubsub_snapshot_*"}},
			),
		},
		{
			name:     "metric type as a service",
			services: serviceList(t, "compute.googleapis.com/instance/cpu/utilization"),
			filters:  types.ListNull(metricNameFilterObjectType),
			wantErr:  "Not a Cloud Monitoring service",
		},
		{
			name:     "duplicate service",
			services: serviceList(t, "kubernetes.io", "kubernetes.io"),
			filters:  types.ListNull(metricNameFilterObjectType),
			wantErr:  "Duplicate service",
		},
		{
			name:     "filter on a service that is not selected",
			services: serviceList(t, "compute.googleapis.com"),
			filters: filterList(t,
				clientmodels.GcpMetricNameFilter{Service: "kubernetes.io", IncludeOnly: []string{"gcp_gke_*"}},
			),
			wantErr: "not collected",
		},
		{
			name:     "two filters for one service",
			services: types.ListNull(types.StringType),
			filters: filterList(t,
				clientmodels.GcpMetricNameFilter{Service: "kubernetes.io", IncludeOnly: []string{"gcp_gke_node_*"}},
				clientmodels.GcpMetricNameFilter{Service: "kubernetes.io", ExcludeOnly: []string{"gcp_gke_pod_*"}},
			),
			wantErr: "Duplicate metric name filter",
		},
		{
			name:     "include and exclude",
			services: types.ListNull(types.StringType),
			filters: filterList(t, clientmodels.GcpMetricNameFilter{
				Service:     "kubernetes.io",
				IncludeOnly: []string{"gcp_gke_*"},
				ExcludeOnly: []string{"gcp_gke_pod_*"},
			}),
			wantErr: "Invalid metric name filter",
		},
		{
			name:     "metric type as a pattern",
			services: types.ListNull(types.StringType),
			filters: filterList(t, clientmodels.GcpMetricNameFilter{
				Service:     "compute.googleapis.com",
				IncludeOnly: []string{"compute.googleapis.com/instance/cpu/utilization"},
			}),
			wantErr: "Not an Oodle metric name",
		},
		{
			// References are resolved after validate, so an unknown value is
			// not an error.
			name:     "unknown services",
			services: types.ListUnknown(types.StringType),
			filters: filterList(t,
				clientmodels.GcpMetricNameFilter{Service: "kubernetes.io", IncludeOnly: []string{"gcp_gke_*"}},
			),
		},
		{
			name:     "filter without a service",
			services: types.ListNull(types.StringType),
			filters: types.ListValueMust(metricNameFilterObjectType, []attr.Value{
				types.ObjectValueMust(metricNameFilterAttrTypes, map[string]attr.Value{
					"service":      types.StringNull(),
					"include_only": types.ListValueMust(types.StringType, []attr.Value{types.StringValue("gcp_gke_*")}),
					"exclude_only": types.ListNull(types.StringType),
				}),
			}),
			wantErr: "Missing service",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			diags := &diag.Diagnostics{}
			validateMetricSelection(context.Background(), test.services, test.filters, diags)
			if test.wantErr == "" {
				assert.False(t, diags.HasError())
				return
			}
			assert.True(t, diags.HasError())
			found := false
			for _, d := range diags.Errors() {
				if strings.Contains(d.Summary(), test.wantErr) {
					found = true
				}
			}
			assert.True(t, found)
		})
	}
}
