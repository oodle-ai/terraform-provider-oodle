package provider

import (
	"context"
	"fmt"
	"maps"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/rubrikinc/testwell/assert"
)

// harness calls the provider as Terraform does, so that a test sees the
// plans, the defaults and the replacements, and not only the conversions.
type harness struct {
	t      *testing.T
	api    *fakeSLOAPI
	server tfprotov6.ProviderServer
	name   string
	schema *tfprotov6.Schema
	typ    tftypes.Object
}

func newHarness(t *testing.T, resourceName string) *harness {
	t.Helper()
	ctx := context.Background()
	api := newFakeSLOAPI(t)
	web := httptest.NewServer(api)
	t.Cleanup(web.Close)

	server := providerserver.NewProtocol6(New("test")())()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	assert.Nil(t, err)
	config := fromJSON(t, schemas.Provider.ValueType(),
		fmt.Sprintf(`{"deployment_url":%q,"instance":"inst","api_key":"key"}`, web.URL))
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: dynamic(t, schemas.Provider.ValueType(), config),
	})
	assert.Nil(t, err)
	noErrors(t, configured.Diagnostics)

	schema := schemas.ResourceSchemas[resourceName]
	if schema == nil {
		t.Fatalf("no resource %s", resourceName)
	}
	typ, ok := schema.ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("resource schema does not describe an object")
	}
	return &harness{t: t, api: api, server: server, name: resourceName, schema: schema, typ: typ}
}

// fromJSON makes a value from JSON. An attribute that is not there is null.
func fromJSON(t *testing.T, typ tftypes.Type, text string) tftypes.Value {
	t.Helper()
	v, err := (tfprotov6.RawState{JSON: []byte(text)}).Unmarshal(typ)
	if err != nil {
		t.Fatalf("bad config: %v\n%s", err, text)
	}
	return v
}

func dynamic(t *testing.T, typ tftypes.Type, v tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()
	d, err := tfprotov6.NewDynamicValue(typ, v)
	assert.Nil(t, err)
	return &d
}

func noErrors(t *testing.T, diags []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("%s: %s (%s)", d.Summary, d.Detail, d.Attribute)
		}
	}
}

func (h *harness) value(d *tfprotov6.DynamicValue) tftypes.Value {
	h.t.Helper()
	v, err := d.Unmarshal(h.typ)
	assert.Nil(h.t, err)
	return v
}

// proposed makes the value that Terraform gives to a plan: the config, with
// the prior value of each computed attribute that the config does not set.
func proposed(t *testing.T, attrs []*tfprotov6.SchemaAttribute, config, prior tftypes.Value) tftypes.Value {
	t.Helper()
	if config.IsNull() || !config.IsKnown() || prior.IsNull() {
		return config
	}
	var values, before map[string]tftypes.Value
	assert.Nil(t, config.As(&values))
	assert.Nil(t, prior.As(&before))
	// As gives the map of the config itself, which must not change.
	values = maps.Clone(values)
	for _, a := range attrs {
		switch {
		case values[a.Name].IsNull() && a.Computed:
			values[a.Name] = before[a.Name]
		case a.NestedType != nil && a.NestedType.Nesting == tfprotov6.SchemaObjectNestingModeSingle:
			values[a.Name] = proposed(t, a.NestedType.Attributes, values[a.Name], before[a.Name])
		}
	}
	return tftypes.NewValue(config.Type(), values)
}

func (h *harness) validate(config string) []*tfprotov6.Diagnostic {
	h.t.Helper()
	resp, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: h.name,
		Config:   dynamic(h.t, h.typ, fromJSON(h.t, h.typ, config)),
	})
	assert.Nil(h.t, err)
	return resp.Diagnostics
}

// plan returns the planned value and the attributes that need a new resource.
func (h *harness) plan(config string, prior tftypes.Value) (tftypes.Value, []string) {
	h.t.Helper()
	noErrors(h.t, h.validate(config))
	c := fromJSON(h.t, h.typ, config)
	resp, err := h.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         h.name,
		PriorState:       dynamic(h.t, h.typ, prior),
		ProposedNewState: dynamic(h.t, h.typ, proposed(h.t, h.schema.Block.Attributes, c, prior)),
		Config:           dynamic(h.t, h.typ, c),
	})
	assert.Nil(h.t, err)
	noErrors(h.t, resp.Diagnostics)

	var replace []string
	for _, p := range resp.RequiresReplace {
		replace = append(replace, p.String())
	}
	return h.value(resp.PlannedState), replace
}

// apply plans and applies a config, and checks that the next plan is empty.
func (h *harness) apply(config string, prior tftypes.Value) tftypes.Value {
	h.t.Helper()
	planned, replace := h.plan(config, prior)
	if !prior.IsNull() {
		assert.Equal(h.t, len(replace), 0)
	}
	resp, err := h.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     h.name,
		PriorState:   dynamic(h.t, h.typ, prior),
		PlannedState: dynamic(h.t, h.typ, planned),
		Config:       dynamic(h.t, h.typ, fromJSON(h.t, h.typ, config)),
	})
	assert.Nil(h.t, err)
	noErrors(h.t, resp.Diagnostics)
	state := h.value(resp.NewState)
	h.consistent(planned, state)

	state = h.read(state)
	h.noDiff(config, state)
	return state
}

// consistent does the check that Terraform does after an apply: each planned
// value that was known must be in the new state.
func (h *harness) consistent(planned, state tftypes.Value) {
	h.t.Helper()
	diffs, err := planned.Diff(state)
	assert.Nil(h.t, err)
	for _, d := range diffs {
		if d.Value1 != nil && d.Value1.IsFullyKnown() {
			h.t.Errorf("inconsistent result after apply: %v", d)
		}
	}
}

func (h *harness) noDiff(config string, state tftypes.Value) {
	h.t.Helper()
	planned, _ := h.plan(config, state)
	diffs, err := state.Diff(planned)
	assert.Nil(h.t, err)
	for _, d := range diffs {
		h.t.Errorf("permanent diff: %v", d)
	}
}

func (h *harness) read(state tftypes.Value) tftypes.Value {
	h.t.Helper()
	resp, err := h.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName: h.name, CurrentState: dynamic(h.t, h.typ, state),
	})
	assert.Nil(h.t, err)
	noErrors(h.t, resp.Diagnostics)
	return h.value(resp.NewState)
}

func (h *harness) importID(id string) tftypes.Value {
	h.t.Helper()
	resp, err := h.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{
		TypeName: h.name, ID: id,
	})
	assert.Nil(h.t, err)
	noErrors(h.t, resp.Diagnostics)
	return h.read(h.value(resp.ImportedResources[0].State))
}

func (h *harness) none() tftypes.Value {
	return tftypes.NewValue(h.typ, nil)
}

// sentSLO returns the SLO in the last request with a body.
func (h *harness) sentSLO() map[string]any {
	h.t.Helper()
	object, ok := h.api.bodies[len(h.api.bodies)-1]["slo"].(map[string]any)
	if !ok {
		h.t.Fatal("the last request has no slo")
	}
	return object
}

// at reads a value in a state, for example "alerts.burn_rate.period".
func at(t *testing.T, v tftypes.Value, attribute string) tftypes.Value {
	t.Helper()
	for _, name := range strings.Split(attribute, ".") {
		var values map[string]tftypes.Value
		assert.Nil(t, v.As(&values))
		v = values[name]
	}
	return v
}

func text(t *testing.T, v tftypes.Value, attribute string) string {
	t.Helper()
	var s string
	assert.Nil(t, at(t, v, attribute).As(&s))
	return s
}

const (
	eventsConfig = `{"name":"Availability","window":"30d","target_percent":99.9,
		"good_expr":"good[30d]\n","total_expr":"total[30d]\n"%s}`
	monitorID = "5D0C8B1A-3e2f-4a6b-9c7d-8e1f2a3b4c5d"
)

func events(more string) string { return fmt.Sprintf(eventsConfig, more) }

func TestSLOHasNoDiffAfterApply(t *testing.T) {
	for name, config := range map[string]string{
		"events with defaults": events(""),
		"every events attribute": events(`,"description":" Text ","service":"checkout","env":"prod","warning_percent":99.95,
			"interval_secs":300,"group_by":["region","az"],"labels":{"team":"a"},"editors":["Owner@Example.com"],
			"more_windows":[{"window":"7d","target_percent":99.5,"warning_percent":99.7}],
			"alerts":{"error_budget":{"critical_percent":80,"warning_percent":50,"notifier_ids":["n2","n1"],"message":"Hi\n"},
			"burn_rate":{"period":"6h","burn_rate":4,"notifier_ids":["n1"]}}`),
		"alerts with defaults": events(`,"alerts":{"error_budget":{},"burn_rate":{}}`),
		"empty collections":    events(`,"service":"","labels":{},"editors":[],"group_by":[],"more_windows":[],"alerts":{}`),
		"time_slice":           `{"name":"Latency","kind":"time_slice","window":"30d","target_percent":99,"good_expr":"x < bool 1","group_by":["region"]}`,
		"monitor": `{"name":"Uptime","kind":"monitor","target_percent":99.9,"monitor_ids":["` + monitorID + `"],
			"more_windows":[{"window":"30d","target_percent":99.5},{"window":"90d","target_percent":99}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, "oodle_slo")
			state := h.apply(config, h.none())
			assert.Equal(t, text(t, state, "id"), "slo-1")

			// The import of the same SLO gives a state that the config
			// matches, except for the form of its text.
			imported := h.importID("slo-1")
			assert.Equal(t, text(t, imported, "kind"), text(t, state, "kind"))
			assert.Equal(t, text(t, imported, "good_expr"), strings.TrimSpace(text(t, state, "good_expr")))
		})
	}
}

func TestSLOUpdateLeavesServerDefaultsToTheServer(t *testing.T) {
	h := newHarness(t, "oodle_slo")
	state := h.apply(events(`,"alerts":{"burn_rate":{}}`), h.none())
	assert.Equal(t, h.api.slos["slo-1"].IntervalSecs, int64(300))

	// The shorter window has another interval and another recommended limit.
	short := strings.ReplaceAll(events(`,"alerts":{"burn_rate":{}}`), "30d", "7d")
	state = h.apply(short, state)
	assert.Equal(t, text(t, state, "id"), "slo-1")
	assert.Equal(t, h.api.slos["slo-1"].IntervalSecs, int64(60))
	assert.Equal(t, h.api.slos["slo-1"].Alerts.BurnRate.BurnRate, 16.8)
	_, has := h.sentSLO()["interval_secs"]
	assert.False(t, has)
}

func TestSLORemovesAlertsAndEditors(t *testing.T) {
	h := newHarness(t, "oodle_slo")
	state := h.apply(events(`,"editors":["a@example.com"],"alerts":{"error_budget":{},"burn_rate":{}}`), h.none())
	assert.Equal(t, text(t, state, "alerts.error_budget.monitor_id"), "budget-monitor")

	state = h.apply(events(`,"alerts":{"burn_rate":{}}`), state)
	assert.True(t, h.api.slos["slo-1"].Alerts.ErrorBudget == nil)
	assert.Equal(t, len(h.api.slos["slo-1"].Editors), 0)

	h.apply(events(""), state)
	assert.True(t, h.api.slos["slo-1"].Alerts == nil)
	// The server keeps what a request does not have.
	assert.DeepEqual(t, h.sentSLO()["alerts"], map[string]any{})
	assert.DeepEqual(t, h.sentSLO()["editors"], []any{})
}

func TestSLOMonitorKindDoesNotSendTheServerExpression(t *testing.T) {
	const config = `{"name":"%s","kind":"monitor","target_percent":99.9,"monitor_ids":["%s"]}`
	h := newHarness(t, "oodle_slo")
	state := h.apply(fmt.Sprintf(config, "Uptime", monitorID), h.none())
	other := "6d0c8b1a-3e2f-4a6b-9c7d-8e1f2a3b4c5d"
	state = h.apply(fmt.Sprintf(config, "Uptime 2", other), state)
	assert.Equal(t, text(t, state, "good_expr"), "monitors "+other)
	_, has := h.sentSLO()["good_expr"]
	assert.False(t, has)
}

func TestSLOKindNeedsANewSLO(t *testing.T) {
	h := newHarness(t, "oodle_slo")
	state := h.apply(events(""), h.none())
	_, replace := h.plan(`{"name":"Availability","kind":"time_slice","target_percent":99.9,"good_expr":"x"}`, state)
	assert.Equal(t, len(replace), 1)
	assert.True(t, strings.Contains(replace[0], "kind"))
}

func TestSLOShowsChangesMadeOutsideTerraform(t *testing.T) {
	h := newHarness(t, "oodle_slo")
	config := events(`,"alerts":{"error_budget":{}}`)
	state := h.apply(config, h.none())

	h.api.slos["slo-1"].TargetPercent = 99
	h.api.slos["slo-1"].Alerts = nil
	// The migration label is not a change that an apply can undo.
	h.api.slos["slo-1"].Labels = map[string]string{"migrated_from": "datadog"}
	state = h.read(state)
	assert.True(t, at(t, state, "labels").IsNull())
	assert.True(t, at(t, state, "alerts").IsNull())

	h.apply(config, state)
	assert.Equal(t, h.api.slos["slo-1"].TargetPercent, 99.9)
	assert.False(t, h.api.slos["slo-1"].Alerts.ErrorBudget == nil)
}

func TestDeletedOutsideTerraformLeavesTheState(t *testing.T) {
	for resource, config := range map[string]string{
		"oodle_slo":            events(""),
		"oodle_slo_correction": oneTime(""),
	} {
		h := newHarness(t, resource)
		state := h.apply(config, h.none())
		clear(h.api.slos)
		clear(h.api.corrections)
		assert.True(t, h.read(state).IsNull())

		// A destroy of something that is gone is not a failure.
		resp, err := h.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
			TypeName:     resource,
			PriorState:   dynamic(t, h.typ, state),
			PlannedState: dynamic(t, h.typ, h.none()),
			Config:       dynamic(t, h.typ, h.none()),
		})
		assert.Nil(t, err)
		noErrors(t, resp.Diagnostics)
	}
}

func TestSLOValidation(t *testing.T) {
	h := newHarness(t, "oodle_slo")
	monitor := func(more string) string {
		return `{"name":"n","kind":"monitor","target_percent":99,"monitor_ids":["` + monitorID + `"]` + more + `}`
	}
	short := func(more string) string { return strings.ReplaceAll(events(more), "30d", "7d") }
	for name, config := range map[string]string{
		"target of 100":              strings.Replace(events(""), "99.9", "100", 1),
		"warning below target":       events(`,"warning_percent":99`),
		"bad window":                 strings.Replace(events(""), `"30d"`, `"1w"`, 1),
		"window above 90d":           strings.Replace(events(""), `"30d"`, `"91d"`, 1),
		"same window two times":      events(`,"more_windows":[{"window":"720h","target_percent":99}]`),
		"three more windows":         events(`,"more_windows":[{"window":"1d","target_percent":9},{"window":"2d","target_percent":9},{"window":"3d","target_percent":9}]`),
		"unknown kind":               events(`,"kind":"other"`),
		"events without total_expr":  `{"name":"n","target_percent":99,"good_expr":"g"}`,
		"events with monitors":       events(`,"monitor_ids":["` + monitorID + `"]`),
		"time_slice with total_expr": events(`,"kind":"time_slice"`),
		"monitor with good_expr":     monitor(`,"good_expr":"g"`),
		"monitor with group_by":      monitor(`,"group_by":["a"]`),
		"monitor with interval":      monitor(`,"interval_secs":120`),
		"monitor without monitors":   `{"name":"n","kind":"monitor","target_percent":99,"monitor_ids":[]}`,
		"bad monitor ID":             `{"name":"n","kind":"monitor","target_percent":99,"monitor_ids":["x"]}`,
		"interval of a long window":  events(`,"interval_secs":60`),
		"interval above the limit":   short(`,"interval_secs":301`),
		"reserved label":             events(`,"labels":{"slo_id":"x"}`),
		"reserved group":             events(`,"group_by":["slo_id"]`),
		"editor without an at sign":  events(`,"editors":["owner"]`),
		"budget warning too high":    events(`,"alerts":{"error_budget":{"warning_percent":75}}`),
		"bad burn rate period":       events(`,"alerts":{"burn_rate":{"period":"2h"}}`),
		"burn rate too high":         events(`,"alerts":{"burn_rate":{"burn_rate":1000}}`),
	} {
		assert.True(t, len(h.validate(config)) > 0, "accepted: %s", name)
	}
	noErrors(t, h.validate(short(`,"interval_secs":120`)))
	noErrors(t, h.validate(events(`,"alerts":{"burn_rate":{"burn_rate":999}}`)))
}

func TestSLOValidationLeavesUnknownValues(t *testing.T) {
	h := newHarness(t, "oodle_slo")
	values := map[string]tftypes.Value{}
	for name, typ := range h.typ.AttributeTypes {
		values[name] = tftypes.NewValue(typ, tftypes.UnknownValue)
	}
	resp, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: h.name, Config: dynamic(t, h.typ, tftypes.NewValue(h.typ, values)),
	})
	assert.Nil(t, err)
	for _, d := range resp.Diagnostics {
		// Terraform itself refuses a value for a computed attribute.
		if !strings.Contains(d.Detail, "read-only") && !strings.Contains(d.Summary, "Read-Only") {
			t.Errorf("%s: %s", d.Summary, d.Detail)
		}
	}
}

func oneTime(more string) string {
	return `{"slo_id":"slo-1","category":"Deployment","start":"2027-01-09T02:00:00+02:00","end":"2027-01-09T04:00:00.5+02:00"` + more + `}`
}

func weekly(more string) string {
	return `{"slo_query":"env:prod","category":"Other","start":"2027-01-09T00:00:00-05:00",
		"rrule":"RRULE:FREQ=WEEKLY;BYDAY=SA,SU","duration_secs":86400,"timezone":"America/New_York"` + more + `}`
}

func TestSLOCorrectionHasNoDiffAfterApply(t *testing.T) {
	for name, config := range map[string]string{"one time": oneTime(""), "weekly": weekly("")} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, "oodle_slo_correction")
			state := h.apply(config, h.none())
			h.apply(strings.TrimSuffix(config, "}")+`,"description":"Why"}`, state)
			assert.Equal(t, h.api.corrections["correction-1"].Description, "Why")
			assert.Equal(t, text(t, h.importID("correction-1"), "description"), "Why")
		})
	}
}

func TestSLOCorrectionReplacement(t *testing.T) {
	h := newHarness(t, "oodle_slo_correction")
	one := h.apply(oneTime(""), h.none())
	repeated := h.apply(weekly(""), h.none())
	for _, tt := range []struct {
		name, config string
		prior        tftypes.Value
		replace      string
	}{
		{"other SLO", strings.Replace(oneTime(""), "slo-1", "slo-2", 1), one, "slo_id"},
		{"other query", strings.Replace(weekly(""), "prod", "dev", 1), repeated, "slo_query"},
		{"one time to repeated", strings.Replace(weekly(""), `"slo_query":"env:prod"`, `"slo_id":"slo-1"`, 1), one, "rrule"},
		{"repeated to one time", strings.Replace(oneTime(""), `"slo_id":"slo-1"`, `"slo_query":"env:prod"`, 1), repeated, "rrule"},
		{"other rule", strings.Replace(weekly(""), "SA,SU", "SU", 1), repeated, ""},
		{"other end", strings.Replace(oneTime(""), "04:00", "05:00", 1), one, ""},
	} {
		_, replace := h.plan(tt.config, tt.prior)
		if tt.replace == "" {
			assert.Equal(t, len(replace), 0, "%s: %v", tt.name, replace)
			continue
		}
		assert.Equal(t, len(replace), 1, "%s: %v", tt.name, replace)
		assert.True(t, strings.Contains(replace[0], tt.replace), "%s: %v", tt.name, replace)
	}
}

func TestSLOCorrectionValidation(t *testing.T) {
	h := newHarness(t, "oodle_slo_correction")
	for name, config := range map[string]string{
		"no SLO":                `{"category":"Other","start":"2027-01-09T02:00:00Z","end":"2027-01-09T04:00:00Z"}`,
		"ID and query":          oneTime(`,"slo_query":"env:prod"`),
		"unknown category":      strings.Replace(oneTime(""), "Deployment", "Holiday", 1),
		"no end":                `{"slo_id":"a","category":"Other","start":"2027-01-09T02:00:00Z"}`,
		"end before start":      strings.Replace(oneTime(""), "04:00:00.5", "01:00:00", 1),
		"bad start":             strings.Replace(oneTime(""), "2027-01-09T02:00:00+02:00", "tomorrow", 1),
		"duration without rule": oneTime(`,"duration_secs":60`),
		"rule with end":         weekly(`,"end":"2027-01-09T04:00:00Z"`),
		"rule without duration": strings.Replace(weekly(""), `"duration_secs":86400,`, "", 1),
		"duration too short":    strings.Replace(weekly(""), "86400", "59", 1),
		"hourly rule":           strings.Replace(weekly(""), "WEEKLY", "HOURLY", 1),
		"other rule part":       strings.Replace(weekly(""), "BYDAY=SA,SU", "BYHOUR=1", 1),
		"unknown timezone":      strings.Replace(weekly(""), "America/New_York", "Mars/Olympus", 1),
	} {
		assert.True(t, len(h.validate(config)) > 0, "accepted: %s", name)
	}
}
