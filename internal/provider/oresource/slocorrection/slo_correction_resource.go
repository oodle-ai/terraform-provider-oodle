package slocorrection

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"terraform-provider-oodle/internal/oodlehttp"
	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
	"terraform-provider-oodle/internal/provider/oresource"
	"terraform-provider-oodle/internal/validatorutils"
)

var (
	_ resource.Resource                   = &sloCorrectionResource{}
	_ resource.ResourceWithConfigure      = &sloCorrectionResource{}
	_ resource.ResourceWithImportState    = &sloCorrectionResource{}
	_ resource.ResourceWithValidateConfig = &sloCorrectionResource{}
)

type sloCorrectionResource struct {
	oresource.APIBaseResource[*clientmodels.SLOCorrectionEnvelope, *sloCorrectionResourceModel]
}

func NewSLOCorrectionResource() resource.Resource {
	return &sloCorrectionResource{
		APIBaseResource: oresource.NewAPIBaseResource[*clientmodels.SLOCorrectionEnvelope, *sloCorrectionResourceModel](
			func() *sloCorrectionResourceModel { return &sloCorrectionResourceModel{} },
			func() *clientmodels.SLOCorrectionEnvelope { return &clientmodels.SLOCorrectionEnvelope{} },
			func(client *oodlehttp.OodleApiClient) oresource.ModelAPI[*clientmodels.SLOCorrectionEnvelope] {
				return oodlehttp.NewSLOCorrectionClient(client)
			},
		),
	}
}

// Metadata returns the resource type name.
func (r *sloCorrectionResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_slo_correction"
}

// ValidateConfig finds a config that the server refuses before an apply.
func (r *sloCorrectionResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var model sloCorrectionResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.validate(&resp.Diagnostics)
}

// replaceWhenRepeatChanges makes a new correction when rrule is added or
// removed. The server refuses to change a correction for one time into one
// that repeats, or the reverse. It accepts a different rrule.
func replaceWhenRepeatChanges(
	_ context.Context,
	req planmodifier.StringRequest,
	resp *stringplanmodifier.RequiresReplaceIfFuncResponse,
) {
	resp.RequiresReplace = req.StateValue.IsNull() != req.PlanValue.IsNull()
}

// Schema defines the schema for the resource.
func (r *sloCorrectionResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		Description: "Manages an SLO correction. A correction is a time that does not count against an " +
			"SLO, such as a planned maintenance. An SLO of the kind `events` leaves out the events of " +
			"that time, one of the kind `monitor` leaves out the time, and one of the kind " +
			"`time_slice` counts the time as good. A correction is for one time, with `end`, or it " +
			"repeats, with `rrule` and `duration_secs`. Import a correction by its ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "ID of the correction. Oodle makes it when it creates the correction.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"slo_id": schema.StringAttribute{
				Optional: true,
				Description: "ID of the SLO that the correction is for. Set it or `slo_query`. A change " +
					"makes a new correction.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"slo_query": schema.StringAttribute{
				Optional: true,
				Description: "Selects SLOs by their labels, such as " +
					"`env:prod -team:payments service:(web-* OR api)`. It also applies to SLOs that " +
					"match later. A change makes a new correction.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"category": schema.StringAttribute{
				Required: true,
				Description: "`Scheduled Maintenance`, `Outside Business Hours`, `Deployment` or " +
					"`Other`.",
				Validators: []validator.String{
					validatorutils.NewChoiceValidator(map[string]struct{}{
						"Scheduled Maintenance": {}, "Outside Business Hours": {}, "Deployment": {}, "Other": {},
					}),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "Why the time does not count.",
			},
			"start": schema.StringAttribute{
				Required: true,
				Description: "Start of the correction, or of its first occurrence, as an RFC 3339 time " +
					"such as `2027-01-09T02:00:00Z`. It can be in the past.",
			},
			"end": schema.StringAttribute{
				Optional:    true,
				Description: "End of a correction for one time, as an RFC 3339 time.",
			},
			"rrule": schema.StringAttribute{
				Optional: true,
				Description: "Makes the correction repeat, as an iCalendar rule such as " +
					"`FREQ=WEEKLY;BYDAY=SA,SU`. FREQ is DAILY, WEEKLY, MONTHLY or YEARLY. INTERVAL, " +
					"COUNT, UNTIL and BYDAY are permitted. If you add it or remove it, Terraform makes " +
					"a new correction.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(
						replaceWhenRepeatChanges,
						"Makes a new correction when it is added or removed.",
						"Makes a new correction when it is added or removed.",
					),
				},
			},
			"duration_secs": schema.Int64Attribute{
				Optional:    true,
				Description: "Length of each occurrence of a correction with an `rrule`, in seconds.",
			},
			"timezone": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(defaultTimezone),
				Description: "Time zone of the repeats, such as `America/New_York`. An occurrence keeps " +
					"its local time when the clocks change. The default is `UTC`.",
			},
			"created_by": schema.StringAttribute{
				Computed: true,
				Description: "User who created the correction. It can be empty for a correction that an " +
					"API key created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}
