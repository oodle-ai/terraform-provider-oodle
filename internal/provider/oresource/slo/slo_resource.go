package slo

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-oodle/internal/oodlehttp"
	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
	"terraform-provider-oodle/internal/provider/oresource"
	"terraform-provider-oodle/internal/validatorutils"
)

var (
	_ resource.Resource                   = &sloResource{}
	_ resource.ResourceWithConfigure      = &sloResource{}
	_ resource.ResourceWithImportState    = &sloResource{}
	_ resource.ResourceWithValidateConfig = &sloResource{}
)

type sloResource struct {
	oresource.APIBaseResource[*clientmodels.SLOEnvelope, *sloResourceModel]
}

func NewSLOResource() resource.Resource {
	return &sloResource{
		APIBaseResource: oresource.NewAPIBaseResource[*clientmodels.SLOEnvelope, *sloResourceModel](
			func() *sloResourceModel { return &sloResourceModel{} },
			func() *clientmodels.SLOEnvelope { return &clientmodels.SLOEnvelope{} },
			func(client *oodlehttp.OodleApiClient) oresource.ModelAPI[*clientmodels.SLOEnvelope] {
				return oodlehttp.NewSLOClient(client)
			},
		),
	}
}

// Metadata returns the resource type name.
func (r *sloResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_slo"
}

// ValidateConfig finds a config that the server refuses before an apply.
func (r *sloResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var model sloResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.validate(ctx, &resp.Diagnostics)
}

func notifierIDsAttribute() schema.SetAttribute {
	return schema.SetAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: "IDs of the notifiers that get the alert.",
	}
}

func messageAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Description: "Text of the notification. If you do not set it, Oodle writes one.",
	}
}

func monitorIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Computed:    true,
		Description: "ID of the monitor that Oodle keeps for the alert.",
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
		},
	}
}

// Schema defines the schema for the resource.
//
// interval_secs, good_expr and burn_rate are computed and have no static
// default, because the server finds their values from other attributes.
func (r *sloResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an SLO (service level objective). An SLO is the share of good events, or " +
			"of good time, in a rolling window, and the target for that share. Oodle keeps the " +
			"recording rules and the alerts of the SLO, and changes them with it. Import an SLO by " +
			"its ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				Description: "ID of the SLO. Oodle makes it when it creates the SLO. It is the label " +
					"slo_id of the metrics of the SLO.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Display name of the SLO.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "What the SLO promises. It can have links.",
			},
			"service": schema.StringAttribute{
				Optional: true,
				Description: "Service that the SLO is for, as the service catalog names it. The SLO " +
					"shows on the page of that service.",
			},
			"env": schema.StringAttribute{
				Optional: true,
				Description: "Environment that the SLO is for. An SLO without one shows in every " +
					"environment.",
			},
			"kind": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(kindEvents),
				Description: "What the SLO measures. `events` is the share of good events. " +
					"`time_slice` is the share of time that is good. `monitor` is the share of time " +
					"in which none of its monitors has a critical alert. The default is `events`. A " +
					"change makes a new SLO.",
				Validators: []validator.String{
					validatorutils.NewChoiceValidator(map[string]struct{}{
						kindEvents: {}, kindTimeSlice: {}, kindMonitor: {},
					}),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"window": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(defaultWindow),
				Description: "Rolling window, such as `7d` or `30d`, from `1h` to `90d`. The default is " +
					"`7d`.",
			},
			"target_percent": schema.Float64Attribute{
				Required:    true,
				Description: "Target, such as 99.9. It is above 0 and below 100.",
			},
			"warning_percent": schema.Float64Attribute{
				Optional: true,
				Description: "Target above `target_percent`. The SLO shows a warning when its status is " +
					"below it.",
			},
			"more_windows": schema.ListNestedAttribute{
				Optional: true,
				Description: "Up to 2 more windows, each with a target of its own. The status and the " +
					"alerts of the SLO are those of `window`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"window": schema.StringAttribute{
							Required:    true,
							Description: "Rolling window, such as `30d`.",
						},
						"target_percent": schema.Float64Attribute{
							Required:    true,
							Description: "Target in this window.",
						},
						"warning_percent": schema.Float64Attribute{
							Optional:    true,
							Description: "Target above `target_percent` that gives a warning.",
						},
					},
				},
			},
			"good_expr": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "PromQL expression. For the kind `events`, it counts the good events in " +
					"`window`, for example `sum_over_time((sum(increase(good_total[5m])))[30d:5m])`. " +
					"For the kind `time_slice`, it is 1 in a good interval and 0 in a bad one. It must " +
					"return one series with no labels, or one for each group of `group_by`. For the " +
					"kind `monitor`, Oodle writes it.",
			},
			"total_expr": schema.StringAttribute{
				Optional: true,
				Description: "PromQL expression that counts all events in `window`, with the same rules " +
					"as `good_expr`. Only the kind `events` has it.",
			},
			"group_by": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Up to 5 label names. The SLO then also has a status for each combination " +
					"of their values. The expressions must return one series for each group, for " +
					"example with `sum by (region) (...)`.",
			},
			"monitor_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "IDs of the 1 to 20 monitors of an SLO of the kind `monitor`.",
			},
			"interval_secs": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				Description: "How often Oodle calculates the SLO, in seconds, from 60 to 300. The " +
					"default is 60. It is always 300 for the kind `events` with a window above `7d`, " +
					"and always 60 for the kind `monitor`.",
			},
			"labels": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "More labels of the SLO, such as its team. They are on the metric " +
					"oodle_slo_info only. A correction can select SLOs by them.",
			},
			"editors": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Emails of the users who can change the SLO, together with its creator and " +
					"the admins. If you do not set it, every user with the Editor role can. If you set " +
					"it, use an API key of an admin or of one of these users, or the provider cannot " +
					"change the SLO again.",
			},
			"alerts": schema.SingleNestedAttribute{
				Optional: true,
				Description: "Alerts of the SLO. Oodle writes their queries. If you remove an alert, " +
					"Oodle deletes its monitor.",
				Attributes: map[string]schema.Attribute{
					"error_budget": schema.SingleNestedAttribute{
						Optional: true,
						Description: "Alerts when a share of the error budget is used. An empty object " +
							"uses the defaults.",
						Attributes: map[string]schema.Attribute{
							"critical_percent": schema.Float64Attribute{
								Optional: true,
								Computed: true,
								Default:  float64default.StaticFloat64(defaultBudgetCritical),
								Description: "Used share of the error budget that is critical, above 0 " +
									"and at most 100. The default is 75.",
							},
							"warning_percent": schema.Float64Attribute{
								Optional:    true,
								Description: "Share below `critical_percent` that gives a warning.",
							},
							"notifier_ids": notifierIDsAttribute(),
							"message":      messageAttribute(),
							"monitor_id":   monitorIDAttribute(),
						},
					},
					"burn_rate": schema.SingleNestedAttribute{
						Optional: true,
						Description: "Alerts when the error budget is used too fast. An empty object " +
							"uses the defaults.",
						Attributes: map[string]schema.Attribute{
							"period": schema.StringAttribute{
								Optional: true,
								Computed: true,
								Default:  stringdefault.StaticString(defaultBurnPeriod),
								Description: "Time to check: `1h` for a sudden outage, `6h` for a lasting " +
									"problem, or `24h` for a slow leak. The default is `1h`.",
								Validators: []validator.String{
									validatorutils.NewChoiceValidator(map[string]struct{}{
										"1h": {}, "6h": {}, "24h": {},
									}),
								},
							},
							"burn_rate": schema.Float64Attribute{
								Optional: true,
								Computed: true,
								Description: "Burn rate that is too high. At a burn rate of 1, the error " +
									"budget lasts exactly the window. If you do not set it, Oodle uses " +
									"the recommended limit for the period, the window and the target.",
							},
							"notifier_ids": notifierIDsAttribute(),
							"message":      messageAttribute(),
							"monitor_id":   monitorIDAttribute(),
						},
					},
				},
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "User who created the SLO. It can be empty for an SLO that an API key created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}
