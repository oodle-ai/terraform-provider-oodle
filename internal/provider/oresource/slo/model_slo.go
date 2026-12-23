package slo

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
	"terraform-provider-oodle/internal/resourceutils"
)

const (
	kindEvents    = "events"
	kindTimeSlice = "time_slice"
	kindMonitor   = "monitor"

	// migratedLabel is on an SLO that a migration made. The server adds it
	// again to each update that does not have it.
	migratedLabel = "migrated_from"
)

type sloResourceModel struct {
	ID             types.String  `tfsdk:"id"`
	Name           types.String  `tfsdk:"name"`
	Description    types.String  `tfsdk:"description"`
	Service        types.String  `tfsdk:"service"`
	Env            types.String  `tfsdk:"env"`
	Kind           types.String  `tfsdk:"kind"`
	Window         types.String  `tfsdk:"window"`
	TargetPercent  types.Float64 `tfsdk:"target_percent"`
	WarningPercent types.Float64 `tfsdk:"warning_percent"`
	MoreWindows    types.List    `tfsdk:"more_windows"`
	GoodExpr       types.String  `tfsdk:"good_expr"`
	TotalExpr      types.String  `tfsdk:"total_expr"`
	GroupBy        types.List    `tfsdk:"group_by"`
	MonitorIDs     types.Set     `tfsdk:"monitor_ids"`
	IntervalSecs   types.Int64   `tfsdk:"interval_secs"`
	Labels         types.Map     `tfsdk:"labels"`
	Editors        types.Set     `tfsdk:"editors"`
	Alerts         types.Object  `tfsdk:"alerts"`
	CreatedBy      types.String  `tfsdk:"created_by"`
}

type windowModel struct {
	Window         types.String  `tfsdk:"window"`
	TargetPercent  types.Float64 `tfsdk:"target_percent"`
	WarningPercent types.Float64 `tfsdk:"warning_percent"`
}

type alertsModel struct {
	ErrorBudget types.Object `tfsdk:"error_budget"`
	BurnRate    types.Object `tfsdk:"burn_rate"`
}

type budgetAlertModel struct {
	CriticalPercent types.Float64 `tfsdk:"critical_percent"`
	WarningPercent  types.Float64 `tfsdk:"warning_percent"`
	NotifierIDs     types.Set     `tfsdk:"notifier_ids"`
	Message         types.String  `tfsdk:"message"`
	MonitorID       types.String  `tfsdk:"monitor_id"`
}

type burnRateAlertModel struct {
	Period      types.String  `tfsdk:"period"`
	BurnRate    types.Float64 `tfsdk:"burn_rate"`
	NotifierIDs types.Set     `tfsdk:"notifier_ids"`
	Message     types.String  `tfsdk:"message"`
	MonitorID   types.String  `tfsdk:"monitor_id"`
}

var (
	windowAttrTypes = map[string]attr.Type{
		"window":          types.StringType,
		"target_percent":  types.Float64Type,
		"warning_percent": types.Float64Type,
	}
	budgetAttrTypes = map[string]attr.Type{
		"critical_percent": types.Float64Type,
		"warning_percent":  types.Float64Type,
		"notifier_ids":     types.SetType{ElemType: types.StringType},
		"message":          types.StringType,
		"monitor_id":       types.StringType,
	}
	burnRateAttrTypes = map[string]attr.Type{
		"period":       types.StringType,
		"burn_rate":    types.Float64Type,
		"notifier_ids": types.SetType{ElemType: types.StringType},
		"message":      types.StringType,
		"monitor_id":   types.StringType,
	}
	alertsAttrTypes = map[string]attr.Type{
		"error_budget": types.ObjectType{AttrTypes: budgetAttrTypes},
		"burn_rate":    types.ObjectType{AttrTypes: burnRateAttrTypes},
	}
)

var _ resourceutils.ResourceModel[*clientmodels.SLOEnvelope] = (*sloResourceModel)(nil)

func (m *sloResourceModel) GetID() types.String {
	return m.ID
}

func (m *sloResourceModel) SetID(id types.String) {
	m.ID = id
}

// FromClientModel reads the answer of the API. The model holds the plan or
// the state before the call, and keeps its values where the server only
// wrote them in another form.
func (m *sloResourceModel) FromClientModel(
	ctx context.Context,
	envelope *clientmodels.SLOEnvelope,
	diagnosticsOut *diag.Diagnostics,
) {
	if envelope.SLO == nil {
		diagnosticsOut.AddError("Empty response", "The API response has no slo.")
		return
	}
	slo := envelope.SLO

	m.ID = types.StringValue(slo.ID)
	m.CreatedBy = types.StringValue(slo.CreatedBy)
	m.Name = resourceutils.KeepText(m.Name, slo.Name)
	m.Description = resourceutils.KeepText(m.Description, slo.Description)
	m.Service = resourceutils.KeepText(m.Service, slo.Service)
	m.Env = resourceutils.KeepText(m.Env, slo.Env)
	m.Kind = types.StringValue(slo.Kind)
	m.Window = resourceutils.KeepText(m.Window, slo.Window)
	m.TargetPercent = resourceutils.KeepPercent(m.TargetPercent, &slo.TargetPercent)
	m.WarningPercent = resourceutils.KeepPercent(m.WarningPercent, slo.WarningPercent)
	m.GoodExpr = resourceutils.KeepText(m.GoodExpr, slo.GoodExpr)
	m.TotalExpr = resourceutils.KeepText(m.TotalExpr, slo.TotalExpr)
	m.IntervalSecs = types.Int64Value(slo.IntervalSecs)
	m.MonitorIDs = resourceutils.KeepStringSet(ctx, m.MonitorIDs, slo.MonitorIDs, diagnosticsOut)
	m.Editors = resourceutils.KeepStringSet(ctx, m.Editors, slo.Editors, diagnosticsOut)

	// The server writes the groups of a monitor SLO, and a config cannot
	// set them.
	groupBy := slo.GroupBy
	if slo.Kind == kindMonitor {
		groupBy = nil
	}
	// An empty list in the config stays empty.
	if len(groupBy) > 0 || m.GroupBy.IsNull() || len(m.GroupBy.Elements()) > 0 {
		m.GroupBy = resourceutils.SliceToStringList(ctx, groupBy, types.ListNull(types.StringType), diagnosticsOut)
	}

	m.readMoreWindows(ctx, slo.MoreWindows, diagnosticsOut)
	m.readLabels(ctx, slo.Labels, diagnosticsOut)
	m.readAlerts(ctx, slo.Alerts, diagnosticsOut)
}

func (m *sloResourceModel) readMoreWindows(
	ctx context.Context,
	got []clientmodels.SLOWindow,
	diagnosticsOut *diag.Diagnostics,
) {
	elementType := types.ObjectType{AttrTypes: windowAttrTypes}
	if len(got) == 0 {
		// An empty list in the config stays empty.
		if m.MoreWindows.IsNull() || m.MoreWindows.IsUnknown() || len(m.MoreWindows.Elements()) > 0 {
			m.MoreWindows = types.ListNull(elementType)
		}
		return
	}

	var prior []windowModel
	if !m.MoreWindows.IsNull() && !m.MoreWindows.IsUnknown() {
		diagnosticsOut.Append(m.MoreWindows.ElementsAs(ctx, &prior, false)...)
	}

	windows := make([]windowModel, 0, len(got))
	for i, w := range got {
		var before windowModel
		if i < len(prior) {
			before = prior[i]
		}
		windows = append(windows, windowModel{
			Window:         resourceutils.KeepText(before.Window, w.Window),
			TargetPercent:  resourceutils.KeepPercent(before.TargetPercent, &w.TargetPercent),
			WarningPercent: resourceutils.KeepPercent(before.WarningPercent, w.WarningPercent),
		})
	}

	list, d := types.ListValueFrom(ctx, elementType, windows)
	diagnosticsOut.Append(d...)
	m.MoreWindows = list
}

func (m *sloResourceModel) readLabels(
	ctx context.Context,
	got map[string]string,
	diagnosticsOut *diag.Diagnostics,
) {
	known := !m.Labels.IsNull() && !m.Labels.IsUnknown()
	labels := map[string]string{}
	for name, value := range got {
		// A config that does not have the label must not show a change that
		// no apply can make.
		if name == migratedLabel && (!known || m.Labels.Elements()[name] == nil) {
			continue
		}
		labels[name] = value
	}

	if len(labels) == 0 {
		if !known || len(m.Labels.Elements()) > 0 {
			m.Labels = types.MapNull(types.StringType)
		}
		return
	}

	v, d := types.MapValueFrom(ctx, types.StringType, labels)
	diagnosticsOut.Append(d...)
	m.Labels = v
}

func (m *sloResourceModel) readAlerts(
	ctx context.Context,
	got *clientmodels.SLOAlerts,
	diagnosticsOut *diag.Diagnostics,
) {
	var prior alertsModel
	hadAlerts := objectAs(ctx, m.Alerts, &prior, diagnosticsOut)
	if got == nil || (got.ErrorBudget == nil && got.BurnRate == nil) {
		// An empty object in the config means no alerts, and stays.
		if hadAlerts && prior.ErrorBudget.IsNull() && prior.BurnRate.IsNull() {
			return
		}
		m.Alerts = types.ObjectNull(alertsAttrTypes)
		return
	}

	next := alertsModel{
		ErrorBudget: types.ObjectNull(budgetAttrTypes),
		BurnRate:    types.ObjectNull(burnRateAttrTypes),
	}
	if a := got.ErrorBudget; a != nil {
		var before budgetAlertModel
		objectAs(ctx, prior.ErrorBudget, &before, diagnosticsOut)
		next.ErrorBudget = objectFrom(ctx, budgetAttrTypes, budgetAlertModel{
			CriticalPercent: resourceutils.KeepPercent(before.CriticalPercent, &a.CriticalPercent),
			WarningPercent:  resourceutils.KeepPercent(before.WarningPercent, a.WarningPercent),
			NotifierIDs:     resourceutils.KeepStringSet(ctx, before.NotifierIDs, a.NotifierIDs, diagnosticsOut),
			Message:         resourceutils.KeepText(before.Message, a.Message),
			MonitorID:       types.StringValue(a.MonitorID),
		}, diagnosticsOut)
	}
	if a := got.BurnRate; a != nil {
		var before burnRateAlertModel
		objectAs(ctx, prior.BurnRate, &before, diagnosticsOut)
		next.BurnRate = objectFrom(ctx, burnRateAttrTypes, burnRateAlertModel{
			Period:      types.StringValue(a.Period),
			BurnRate:    types.Float64Value(a.BurnRate),
			NotifierIDs: resourceutils.KeepStringSet(ctx, before.NotifierIDs, a.NotifierIDs, diagnosticsOut),
			Message:     resourceutils.KeepText(before.Message, a.Message),
			MonitorID:   types.StringValue(a.MonitorID),
		}, diagnosticsOut)
	}
	m.Alerts = objectFrom(ctx, alertsAttrTypes, next, diagnosticsOut)
}

// objectAs reads an object into target. It returns false and leaves target as
// it is when the object has no value.
func objectAs(ctx context.Context, object types.Object, target any, diagnosticsOut *diag.Diagnostics) bool {
	if object.IsNull() || object.IsUnknown() {
		return false
	}

	d := object.As(ctx, target, basetypes.ObjectAsOptions{})
	diagnosticsOut.Append(d...)
	return !d.HasError()
}

func objectFrom(
	ctx context.Context,
	attrTypes map[string]attr.Type,
	value any,
	diagnosticsOut *diag.Diagnostics,
) types.Object {
	object, d := types.ObjectValueFrom(ctx, attrTypes, value)
	diagnosticsOut.Append(d...)
	return object
}

// ToClientModel writes the request. An attribute that is not in the config is
// null, or unknown when the server fills it in. Both leave the field out.
func (m *sloResourceModel) ToClientModel(
	ctx context.Context,
	envelope *clientmodels.SLOEnvelope,
) error {
	var diags diag.Diagnostics
	slo := &clientmodels.SLO{
		ID:             m.ID.ValueString(),
		Name:           m.Name.ValueString(),
		Description:    m.Description.ValueString(),
		Service:        m.Service.ValueString(),
		Env:            m.Env.ValueString(),
		Kind:           m.Kind.ValueString(),
		Window:         m.Window.ValueString(),
		TargetPercent:  m.TargetPercent.ValueFloat64(),
		WarningPercent: m.WarningPercent.ValueFloat64Pointer(),
		GoodExpr:       m.GoodExpr.ValueString(),
		TotalExpr:      m.TotalExpr.ValueString(),
		IntervalSecs:   m.IntervalSecs.ValueInt64(),
		// Empty values and not absent ones: the server keeps what a request
		// does not have, and a config without editors or alerts has none.
		Editors: []string{},
		Alerts:  &clientmodels.SLOAlerts{},
	}

	var err error
	if slo.GroupBy, err = resourceutils.StringListToSlice(ctx, m.GroupBy); err != nil {
		return fmt.Errorf("group_by: %w", err)
	}
	if slo.MonitorIDs, err = resourceutils.StringSetToSlice(ctx, m.MonitorIDs); err != nil {
		return fmt.Errorf("monitor_ids: %w", err)
	}
	editors, err := resourceutils.StringSetToSlice(ctx, m.Editors)
	if err != nil {
		return fmt.Errorf("editors: %w", err)
	}
	slo.Editors = append(slo.Editors, editors...)

	if !m.Labels.IsNull() && !m.Labels.IsUnknown() {
		diags.Append(m.Labels.ElementsAs(ctx, &slo.Labels, false)...)
	}

	if !m.MoreWindows.IsNull() && !m.MoreWindows.IsUnknown() {
		var windows []windowModel
		diags.Append(m.MoreWindows.ElementsAs(ctx, &windows, false)...)
		for _, w := range windows {
			slo.MoreWindows = append(slo.MoreWindows, clientmodels.SLOWindow{
				Window:         w.Window.ValueString(),
				TargetPercent:  w.TargetPercent.ValueFloat64(),
				WarningPercent: w.WarningPercent.ValueFloat64Pointer(),
			})
		}
	}

	var alerts alertsModel
	if objectAs(ctx, m.Alerts, &alerts, &diags) {
		var budget budgetAlertModel
		if objectAs(ctx, alerts.ErrorBudget, &budget, &diags) {
			notifiers, err := resourceutils.StringSetToSlice(ctx, budget.NotifierIDs)
			if err != nil {
				return fmt.Errorf("alerts.error_budget.notifier_ids: %w", err)
			}
			slo.Alerts.ErrorBudget = &clientmodels.SLOBudgetAlert{
				CriticalPercent: budget.CriticalPercent.ValueFloat64(),
				WarningPercent:  budget.WarningPercent.ValueFloat64Pointer(),
				NotifierIDs:     notifiers,
				Message:         budget.Message.ValueString(),
			}
		}

		var burn burnRateAlertModel
		if objectAs(ctx, alerts.BurnRate, &burn, &diags) {
			notifiers, err := resourceutils.StringSetToSlice(ctx, burn.NotifierIDs)
			if err != nil {
				return fmt.Errorf("alerts.burn_rate.notifier_ids: %w", err)
			}
			slo.Alerts.BurnRate = &clientmodels.SLOBurnRateAlert{
				Period:      burn.Period.ValueString(),
				BurnRate:    burn.BurnRate.ValueFloat64(),
				NotifierIDs: notifiers,
				Message:     burn.Message.ValueString(),
			}
		}
	}

	if diags.HasError() {
		return fmt.Errorf("failed to read the SLO: %v", diags.Errors())
	}

	// An update of a monitor SLO can have the good_expr from the state. The
	// server writes it from monitor_ids.
	if slo.Kind == kindMonitor {
		slo.GoodExpr = ""
	}

	envelope.SLO = slo
	return nil
}
