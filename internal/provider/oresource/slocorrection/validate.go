package slocorrection

import (
	"fmt"
	"slices"
	"strings"
	"time"
	// Windows has no time zone files, and each timezone would be refused.
	_ "time/tzdata"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	defaultTimezone = "UTC"
	minLength       = time.Minute
	maxLength       = 366 * 24 * time.Hour
	maxDescription  = 1000
)

var (
	rruleParts       = []string{"FREQ", "INTERVAL", "COUNT", "UNTIL", "BYDAY"}
	rruleFrequencies = []string{"DAILY", "WEEKLY", "MONTHLY", "YEARLY"}
)

func isKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

func isEmptyText(v types.String) bool {
	return isKnown(v) && strings.TrimSpace(v.ValueString()) == ""
}

// validate finds a config that the server refuses. The server finds it only
// at apply, when other resources can already be changed. A value that is not
// known yet is left to the server.
func (m *sloCorrectionResourceModel) validate(diagnosticsOut *diag.Diagnostics) {
	fail := func(name, format string, args ...any) {
		diagnosticsOut.AddAttributeError(path.Root(name), "Invalid "+name, fmt.Sprintf(format, args...))
	}

	for name, value := range map[string]types.String{
		"slo_id": m.SLOID, "slo_query": m.SLOQuery, "rrule": m.RRule, "end": m.End, "timezone": m.Timezone,
	} {
		if isEmptyText(value) {
			fail(name, "It cannot be empty. Remove it, or set a value.")
		}
	}

	switch {
	case m.SLOID.IsNull() && m.SLOQuery.IsNull():
		fail("slo_id", "Set slo_id or slo_query.")
	case isKnown(m.SLOID) && isKnown(m.SLOQuery):
		fail("slo_query", "Set slo_id or slo_query, and not both.")
	}

	if len(strings.TrimSpace(m.Description.ValueString())) > maxDescription {
		fail("description", "It can have at most %d characters.", maxDescription)
	}

	if isKnown(m.Timezone) {
		if _, err := time.LoadLocation(strings.TrimSpace(m.Timezone.ValueString())); err != nil {
			fail("timezone", "%q must be a name such as America/New_York.", m.Timezone.ValueString())
		}
	}

	parse := func(name string, value types.String) (time.Time, bool) {
		if !isKnown(value) || isEmptyText(value) {
			return time.Time{}, false
		}
		at, err := time.Parse(time.RFC3339, value.ValueString())
		if err != nil {
			fail(name, "%q must be an RFC 3339 time, such as 2027-01-09T02:00:00Z.", value.ValueString())
		}
		return at, err == nil
	}
	start, hasStart := parse("start", m.Start)
	end, hasEnd := parse("end", m.End)
	if hasStart && hasEnd {
		if length := end.Sub(start); length < minLength || length > maxLength {
			fail("end", "A correction must be from 1 minute to 366 days long.")
		}
	}

	if m.RRule.IsUnknown() {
		return
	}
	if m.RRule.IsNull() {
		if m.End.IsNull() {
			fail("end", "Set end for a correction for one time, or rrule and duration_secs for one that repeats.")
		}
		if !m.DurationSecs.IsNull() {
			fail("duration_secs", "It is for a correction with an rrule. Use end.")
		}
		return
	}

	if !m.End.IsNull() {
		fail("end", "A correction with an rrule has no end. Use duration_secs, and UNTIL or COUNT in the rrule.")
	}
	if m.DurationSecs.IsNull() {
		fail("duration_secs", "A correction with an rrule must have it.")
	}
	if isKnown(m.DurationSecs) {
		secs := m.DurationSecs.ValueInt64()
		if secs < int64(minLength/time.Second) || secs > int64(maxLength/time.Second) {
			fail("duration_secs", "A correction must be from 1 minute to 366 days long.")
		}
	}
	if !isEmptyText(m.RRule) {
		if err := validateRRule(m.RRule.ValueString()); err != nil {
			fail("rrule", "%v.", err)
		}
	}
}

func validateRRule(rule string) error {
	frequency := ""
	for _, part := range strings.Split(strings.TrimPrefix(strings.TrimSpace(rule), rrulePrefix), ";") {
		name, value, _ := strings.Cut(part, "=")
		name = strings.ToUpper(name)
		if !slices.Contains(rruleParts, name) {
			return fmt.Errorf("%q is not permitted; use %s", part, strings.Join(rruleParts, ", "))
		}
		if name == "FREQ" {
			frequency = strings.ToUpper(value)
		}
	}
	if !slices.Contains(rruleFrequencies, frequency) {
		return fmt.Errorf("FREQ must be one of %s", strings.Join(rruleFrequencies, ", "))
	}

	return nil
}
