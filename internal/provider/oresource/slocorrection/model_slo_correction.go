package slocorrection

import (
	"context"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
	"terraform-provider-oodle/internal/resourceutils"
)

const rrulePrefix = "RRULE:"

type sloCorrectionResourceModel struct {
	ID           types.String `tfsdk:"id"`
	SLOID        types.String `tfsdk:"slo_id"`
	SLOQuery     types.String `tfsdk:"slo_query"`
	Category     types.String `tfsdk:"category"`
	Description  types.String `tfsdk:"description"`
	Start        types.String `tfsdk:"start"`
	End          types.String `tfsdk:"end"`
	RRule        types.String `tfsdk:"rrule"`
	DurationSecs types.Int64  `tfsdk:"duration_secs"`
	Timezone     types.String `tfsdk:"timezone"`
	CreatedBy    types.String `tfsdk:"created_by"`
}

var _ resourceutils.ResourceModel[*clientmodels.SLOCorrectionEnvelope] = (*sloCorrectionResourceModel)(nil)

func (m *sloCorrectionResourceModel) GetID() types.String {
	return m.ID
}

func (m *sloCorrectionResourceModel) SetID(id types.String) {
	m.ID = id
}

// FromClientModel reads the answer of the API. The model holds the plan or
// the state before the call, and keeps its values where the server only
// wrote them in another form.
func (m *sloCorrectionResourceModel) FromClientModel(
	_ context.Context,
	envelope *clientmodels.SLOCorrectionEnvelope,
	diagnosticsOut *diag.Diagnostics,
) {
	if envelope.Correction == nil {
		diagnosticsOut.AddError("Empty response", "The API response has no correction.")
		return
	}
	c := envelope.Correction

	m.ID = types.StringValue(c.ID)
	m.SLOID = resourceutils.KeepText(m.SLOID, c.SLOID)
	m.SLOQuery = resourceutils.KeepText(m.SLOQuery, c.SLOQuery)
	m.Category = resourceutils.KeepText(m.Category, c.Category)
	m.Description = resourceutils.KeepText(m.Description, c.Description)
	m.Start = keepTime(m.Start, c.Start)
	m.End = keepTime(m.End, c.End)
	m.Timezone = resourceutils.KeepText(m.Timezone, c.Timezone)
	m.CreatedBy = types.StringValue(c.CreatedBy)

	// The server removes the prefix of an iCalendar line.
	if m.RRule.IsNull() || m.RRule.IsUnknown() ||
		strings.TrimPrefix(strings.TrimSpace(m.RRule.ValueString()), rrulePrefix) != c.RRule {
		m.RRule = resourceutils.KeepText(types.StringNull(), c.RRule)
	}

	m.DurationSecs = types.Int64Null()
	if c.DurationSecs != 0 {
		m.DurationSecs = types.Int64Value(c.DurationSecs)
	}
}

// keepTime reads a time that the server writes in UTC and cuts to seconds.
// The config can have another offset for the same time.
func keepTime(prior types.String, got string) types.String {
	if got == "" {
		return types.StringNull()
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		before, err := time.Parse(time.RFC3339, prior.ValueString())
		after, afterErr := time.Parse(time.RFC3339, got)
		if err == nil && afterErr == nil && before.Unix() == after.Unix() {
			return prior
		}
	}

	return types.StringValue(got)
}

func (m *sloCorrectionResourceModel) ToClientModel(
	_ context.Context,
	envelope *clientmodels.SLOCorrectionEnvelope,
) error {
	envelope.Correction = &clientmodels.SLOCorrection{
		ID:           m.ID.ValueString(),
		SLOID:        m.SLOID.ValueString(),
		SLOQuery:     m.SLOQuery.ValueString(),
		Category:     m.Category.ValueString(),
		Description:  m.Description.ValueString(),
		Start:        m.Start.ValueString(),
		End:          m.End.ValueString(),
		RRule:        m.RRule.ValueString(),
		DurationSecs: m.DurationSecs.ValueInt64(),
		Timezone:     m.Timezone.ValueString(),
	}
	return nil
}
