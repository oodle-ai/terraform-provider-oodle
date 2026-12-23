package slo

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	defaultWindow         = "7d"
	defaultBudgetCritical = 75
	defaultBurnPeriod     = "1h"
	minWindow             = time.Hour
	maxWindow             = 90 * 24 * time.Hour
	longWindow            = 7 * 24 * time.Hour
	minIntervalSecs       = 60
	maxIntervalSecs       = 300
	maxMoreWindows        = 2
	maxMonitors           = 20
	maxGroupBy            = 5
	maxEditors            = 100
	maxDescription        = 1000
	reservedLabelPrefix   = "slo_"
)

var (
	windowRE    = regexp.MustCompile(`^([1-9][0-9]{0,6})([mhd])$`)
	labelNameRE = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
)

// checker collects the problems of one config. The server refuses the same
// values, but only at apply, when other resources can already be changed.
// A value that is not known yet is left to the server.
type checker struct {
	ctx   context.Context
	diags *diag.Diagnostics
}

func (c checker) fail(at path.Path, format string, args ...any) {
	c.diags.AddAttributeError(at, "Invalid "+at.String(), fmt.Sprintf(format, args...))
}

func isKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

func parseWindow(window string) (time.Duration, error) {
	parts := windowRE.FindStringSubmatch(strings.TrimSpace(window))
	if parts == nil {
		return 0, fmt.Errorf("%q must be a number and m, h or d, such as 7d or 24h", window)
	}

	n, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, err
	}
	unit := map[string]time.Duration{"m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[parts[2]]
	length := time.Duration(n) * unit
	if length < minWindow || length > maxWindow {
		return 0, fmt.Errorf("%q must be from 1h to 90d", window)
	}

	return length, nil
}

// window checks a window and returns its length, or 0 when it has none.
func (c checker) window(at path.Path, value types.String) time.Duration {
	if !isKnown(value) {
		return 0
	}
	length, err := parseWindow(value.ValueString())
	if err != nil {
		c.fail(at, "%v.", err)
	}

	return length
}

// percents checks a target and its warning target. The negated comparisons
// also refuse NaN.
func (c checker) percents(at path.Path, target, warning types.Float64) {
	t := target.ValueFloat64()
	if isKnown(target) && !(t > 0 && t < 100) {
		c.fail(at.AtName("target_percent"), "It must be above 0 and below 100, for example 99.9.")
		return
	}
	if !isKnown(warning) {
		return
	}
	w := warning.ValueFloat64()
	if !(w < 100) || (isKnown(target) && !(w > t)) {
		c.fail(at.AtName("warning_percent"), "It must be above target_percent and below 100.")
	}
}

func (m *sloResourceModel) validate(ctx context.Context, diagnosticsOut *diag.Diagnostics) {
	c := checker{ctx: ctx, diags: diagnosticsOut}
	root := path.Empty()

	if isKnown(m.Name) && strings.TrimSpace(m.Name.ValueString()) == "" {
		c.fail(path.Root("name"), "It cannot be empty.")
	}
	if len(strings.TrimSpace(m.Description.ValueString())) > maxDescription {
		c.fail(path.Root("description"), "It can have at most %d characters.", maxDescription)
	}
	c.percents(root, m.TargetPercent, m.WarningPercent)

	window := longWindow
	if !m.Window.IsNull() {
		window = c.window(path.Root("window"), m.Window)
	}
	c.moreWindows(m.MoreWindows, window)
	c.kind(m, window)
	c.labels(m.Labels)
	c.editors(m.Editors)
	c.alerts(m)
}

func (c checker) moreWindows(list types.List, first time.Duration) {
	at := path.Root("more_windows")
	if !isKnown(list) {
		return
	}
	if len(list.Elements()) > maxMoreWindows {
		c.fail(at, "An SLO can have at most %d more windows.", maxMoreWindows)
	}

	seen := map[time.Duration]bool{first: true}
	for i, element := range list.Elements() {
		object, ok := element.(types.Object)
		var w windowModel
		if !ok || !objectAs(c.ctx, object, &w, c.diags) {
			continue
		}
		here := at.AtListIndex(i)
		c.percents(here, w.TargetPercent, w.WarningPercent)
		length := c.window(here.AtName("window"), w.Window)
		if length > 0 && seen[length] {
			c.fail(here.AtName("window"), "The SLO already has the window %s.", w.Window.ValueString())
		}
		seen[length] = true
	}
}

// kind checks the attributes that depend on the kind.
func (c checker) kind(m *sloResourceModel, window time.Duration) {
	interval := m.IntervalSecs.ValueInt64()
	intervalPath := path.Root("interval_secs")
	if isKnown(m.IntervalSecs) && (interval < minIntervalSecs || interval > maxIntervalSecs) {
		c.fail(intervalPath, "It must be from %d to %d.", minIntervalSecs, maxIntervalSecs)
		return
	}
	c.groupBy(m.GroupBy)
	if m.Kind.IsUnknown() {
		return
	}

	kind := kindEvents
	if !m.Kind.IsNull() {
		kind = m.Kind.ValueString()
	}

	required := func(name string, value attr.Value) {
		text, isText := value.(types.String)
		if value.IsNull() || (isText && isKnown(text) && strings.TrimSpace(text.ValueString()) == "") {
			c.fail(path.Root(name), "An SLO of kind %s must have it.", kind)
		}
	}
	refused := func(name string, value attr.Value, reason string) {
		if !value.IsNull() {
			c.fail(path.Root(name), "An SLO of kind %s cannot have it. %s", kind, reason)
		}
	}

	switch kind {
	case kindEvents:
		required("good_expr", m.GoodExpr)
		required("total_expr", m.TotalExpr)
		refused("monitor_ids", m.MonitorIDs, "It is for the kind monitor.")
		// The server changes a shorter interval, and Terraform would then
		// report an inconsistent result.
		if isKnown(m.IntervalSecs) && window > longWindow && interval != maxIntervalSecs {
			c.fail(intervalPath, "Oodle always uses %d for a window above 7d. Set %d, or remove it.",
				maxIntervalSecs, maxIntervalSecs)
		}
	case kindTimeSlice:
		required("good_expr", m.GoodExpr)
		refused("total_expr", m.TotalExpr, "Its good_expr is 1 in a good interval and 0 in a bad one.")
		refused("monitor_ids", m.MonitorIDs, "It is for the kind monitor.")
	case kindMonitor:
		required("monitor_ids", m.MonitorIDs)
		refused("good_expr", m.GoodExpr, "Oodle writes it from monitor_ids.")
		refused("total_expr", m.TotalExpr, "Oodle writes the query from monitor_ids.")
		refused("group_by", m.GroupBy, "It always has a status for each monitor.")
		if n := len(m.MonitorIDs.Elements()); isKnown(m.MonitorIDs) && (n == 0 || n > maxMonitors) {
			c.fail(path.Root("monitor_ids"), "It must have from 1 to %d monitors.", maxMonitors)
		}
		for _, element := range m.MonitorIDs.Elements() {
			value, ok := element.(types.String)
			if ok && isKnown(value) && uuid.Validate(strings.TrimSpace(value.ValueString())) != nil {
				c.fail(path.Root("monitor_ids"), "%q is not the ID of a monitor.", value.ValueString())
			}
		}
		if isKnown(m.IntervalSecs) && interval != minIntervalSecs {
			c.fail(intervalPath, "Oodle always uses %d for the kind monitor. Set %d, or remove it.",
				minIntervalSecs, minIntervalSecs)
		}
	}
}

func (c checker) groupBy(list types.List) {
	at := path.Root("group_by")
	if !isKnown(list) {
		return
	}
	if len(list.Elements()) > maxGroupBy {
		c.fail(at, "It can have at most %d labels.", maxGroupBy)
	}

	seen := map[string]bool{}
	for i, element := range list.Elements() {
		value, ok := element.(types.String)
		if !ok || !isKnown(value) {
			continue
		}
		name := value.ValueString()
		if !labelNameRE.MatchString(name) || strings.HasPrefix(name, reservedLabelPrefix) || seen[name] {
			c.fail(at.AtListIndex(i),
				"%q must be a label name that is in the list one time and does not start with %s.",
				name, reservedLabelPrefix)
		}
		seen[name] = true
	}
}

func (c checker) labels(labels types.Map) {
	for name := range labels.Elements() {
		if name == "service" || name == "env" || strings.HasPrefix(name, reservedLabelPrefix) {
			c.fail(path.Root("labels").AtMapKey(name),
				"Oodle sets this label. Use the attributes service and env, and no label that starts with %s.",
				reservedLabelPrefix)
		}
	}
}

func (c checker) editors(editors types.Set) {
	at := path.Root("editors")
	if len(editors.Elements()) > maxEditors {
		c.fail(at, "It can have at most %d emails.", maxEditors)
	}
	for _, element := range editors.Elements() {
		value, ok := element.(types.String)
		if ok && isKnown(value) && !strings.Contains(value.ValueString(), "@") {
			c.fail(at, "%q is not an email.", value.ValueString())
		}
	}
}

func (c checker) alerts(m *sloResourceModel) {
	var alerts alertsModel
	if !objectAs(c.ctx, m.Alerts, &alerts, c.diags) {
		return
	}

	var budget budgetAlertModel
	if objectAs(c.ctx, alerts.ErrorBudget, &budget, c.diags) {
		at := path.Root("alerts").AtName("error_budget")
		critical := float64(defaultBudgetCritical)
		if isKnown(budget.CriticalPercent) {
			critical = budget.CriticalPercent.ValueFloat64()
		}
		if !(critical > 0 && critical <= 100) {
			c.fail(at.AtName("critical_percent"), "It must be above 0 and at most 100.")
		}
		warning := budget.WarningPercent.ValueFloat64()
		if isKnown(budget.WarningPercent) && !budget.CriticalPercent.IsUnknown() &&
			!(warning > 0 && warning < critical) {
			c.fail(at.AtName("warning_percent"), "It must be above 0 and below critical_percent, which is %g.", critical)
		}
	}

	var burn burnRateAlertModel
	if objectAs(c.ctx, alerts.BurnRate, &burn, c.diags) && isKnown(burn.BurnRate) {
		at := path.Root("alerts").AtName("burn_rate").AtName("burn_rate")
		rate := burn.BurnRate.ValueFloat64()
		if !(rate > 0) {
			c.fail(at, "It must be above 0.")
			return
		}

		target := m.TargetPercent.ValueFloat64()
		if !isKnown(m.TargetPercent) || !(target > 0 && target < 100) {
			return
		}
		// The server rounds the limit in the same way.
		highest := math.Round(100/(100-target)*1e6) / 1e6
		if rate >= highest {
			c.fail(at, "It must be below %g, which is the burn rate when every event is bad.", highest)
		}
	}
}
