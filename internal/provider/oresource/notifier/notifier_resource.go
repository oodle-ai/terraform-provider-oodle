package notifier

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-oodle/internal/resourceutils"

	"terraform-provider-oodle/internal/oodlehttp"
	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
	"terraform-provider-oodle/internal/oodlehttp/clientmodels/oprom"
	"terraform-provider-oodle/internal/provider/oresource"
	"terraform-provider-oodle/internal/validatorutils"
)

const notifiersResource = "notifiers"

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                = &notifierResource{}
	_ resource.ResourceWithConfigure   = &notifierResource{}
	_ resource.ResourceWithImportState = &notifierResource{}
)

type notifierResource struct {
	oresource.BaseResource[*clientmodels.Notifier, *notifierResourceModel]
}

func NewNotifierResource() resource.Resource {
	modelCreator := func() *clientmodels.Notifier {
		return &clientmodels.Notifier{}
	}

	return &notifierResource{
		BaseResource: oresource.NewBaseResource(
			func() *notifierResourceModel {
				return &notifierResourceModel{}
			},
			modelCreator,
			func(oodleHttpClient *oodlehttp.OodleApiClient) *oodlehttp.ModelClient[*clientmodels.Notifier] {
				return oodlehttp.NewModelClient[*clientmodels.Notifier](
					oodleHttpClient,
					notifiersResource,
					modelCreator,
				)
			},
		),
	}
}

func (n *notifierResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notifier"
}

func (n *notifierResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a notifier, a destination that alerts are sent to, such as email, Slack, PagerDuty, Opsgenie, Rootly, Microsoft Teams, Google Chat or a webhook.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Description: "ID of the notifier.",
				Validators: []validator.String{
					validatorutils.NewUUIDValidator(),
				},
			},
			"name": schema.StringAttribute{
				Description: "Name of the notifier.",
				Required:    true,
			},
			"type": schema.StringAttribute{
				Description: "Type of the notifier.",
				Required:    true,
				Validators: []validator.String{
					validatorutils.NewChoiceValidator(clientmodels.NotifierNames),
				},
			},
			"email_config": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Email notifier configuration.",
				Attributes: map[string]schema.Attribute{
					"to": schema.StringAttribute{
						Required:    true,
						Description: "Email address to notify.",
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
			"pagerduty_config": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "PagerDuty notifier configuration.",
				Attributes: map[string]schema.Attribute{
					"service_key": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Default:     validatorutils.NewDefaultString(types.StringValue("")),
						Sensitive:   true,
						Description: "PagerDuty service key for Prometheus Integration.",
					},
					"routing_key": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Default:     validatorutils.NewDefaultString(types.StringValue("")),
						Sensitive:   true,
						Description: "PagerDuty routing key for Events API V2 integration.",
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
			"slack_config": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Slack notifier configuration.",
				Attributes: map[string]schema.Attribute{
					"api_url": schema.StringAttribute{
						Required:    true,
						Description: "Slack API URL.",
						Sensitive:   true,
					},
					"channel": schema.StringAttribute{
						Required:    true,
						Description: "Slack channel to post notifications in.",
					},
					"title_link": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Default:     validatorutils.NewDefaultString(types.StringValue("")),
						Description: "Link to be included in the notification title.",
					},
					"text": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Default:     validatorutils.NewDefaultString(types.StringValue("")),
						Description: "Text to be included in the Slack notification.",
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
			"opsgenie_config": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "OpsGenie notifier configuration.",
				Attributes: map[string]schema.Attribute{
					"api_key": schema.StringAttribute{
						Required:    true,
						Description: "OpsGenie API key.",
						Sensitive:   true,
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
			"webhook_config": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Webhook notifier configuration.",
				Attributes: map[string]schema.Attribute{
					"url": schema.StringAttribute{
						Required:  true,
						Sensitive: true,
					},
					"payload": schema.StringAttribute{
						Optional:   true,
						CustomType: resourceutils.JSONType{},
						Description: "JSON object replacing the default alert " +
							"payload posted to the webhook. Every string key " +
							"and value in this (arbitrarily nested) object is " +
							"rendered as a Go template against the alert data, " +
							"e.g. `{{ .CommonLabels.alertname }}`. Use the " +
							"`toJson` template function to embed structured " +
							"values, e.g. `{{ .CommonLabels | toJson }}`. " +
							"Leave unset to send Oodle's default payload, " +
							"which holds " + oprom.DefaultPayloadKeys() +
							" and `groupKey`. A payload replaces all of them, " +
							"thus keep the keys the endpoint reads. A Rootly " +
							"notifier differs: Oodle adds the default fields " +
							"there rather than replacing them.",
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
			"googlechat_config": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Google chat notifier configuration.",
				Attributes: map[string]schema.Attribute{
					"url": schema.StringAttribute{
						Required:  true,
						Sensitive: true,
					},
					"threading": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Enable threading - subsequent messages for the same group of alerts are posted in a thread",
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
			"msteamsv2_config": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Microsoft Teams notifier configuration.",
				Attributes: map[string]schema.Attribute{
					"webhook_url": schema.StringAttribute{
						Required:    true,
						Sensitive:   true,
						Description: "Microsoft Teams workflow webhook URL.",
					},
					"title": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Default:     validatorutils.NewDefaultString(types.StringValue("")),
						Description: "Title of the Microsoft Teams notification.",
					},
					"text": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Default:     validatorutils.NewDefaultString(types.StringValue("")),
						Description: "Text to be included in the Microsoft Teams notification.",
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
			"rootly_config": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Rootly notifier configuration.",
				Attributes: map[string]schema.Attribute{
					"bearer_token": schema.StringAttribute{
						Required:    true,
						Sensitive:   true,
						Description: "Bearer token secret of the Rootly Alertmanager alert source.",
					},
					"url": schema.StringAttribute{
						Optional: true,
						Computed: true,
						Default:  validatorutils.NewDefaultString(types.StringValue(oprom.RootlyWebhookURL)),
						Description: "Rootly Alertmanager webhook URL. Defaults to " +
							oprom.RootlyWebhookURL + ".",
					},
					"payload": schema.StringAttribute{
						Optional:   true,
						CustomType: resourceutils.JSONType{},
						Description: "JSON object of extra fields sent to " +
							"Rootly, on top of the standard Alertmanager " +
							"body. Every string key and value in this " +
							"(arbitrarily nested) object is rendered as a Go " +
							"template against the alert data. Unlike " +
							"`webhook_config`, this does not replace the " +
							"body: Rootly parses it, and its urgency " +
							"condition reads " +
							"`$.alerts[0].labels._oodle_severity` out of it, " +
							"thus Oodle adds " + oprom.DefaultPayloadKeys() +
							" by default as it delivers the alert. Write only " +
							"your own keys: a key that repeats a default is " +
							"dropped, and one that gives a default another " +
							"value is rejected, because the merge would lose " +
							"it. `groupKey` is not sent, and `version` " +
							"arrives as the number 4, not the string \"4\".",
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
			"victorops_config": schema.SingleNestedAttribute{
				Optional: true,
				Description: "Splunk On-Call (formerly VictorOps) notifier " +
					"configuration. Oodle sends CRITICAL for critical and " +
					"no-data alerts, WARNING for warning alerts, and " +
					"RECOVERY when the alert resolves.",
				Attributes: map[string]schema.Attribute{
					"api_key": schema.StringAttribute{
						Required:  true,
						Sensitive: true,
						Description: "API key of the Splunk On-Call REST " +
							"endpoint integration (Integrations > 3rd Party " +
							"Integrations > REST - Generic). It is the part " +
							"of the endpoint URL between `/alert/` and " +
							"`/$routing_key`.",
					},
					"routing_key": schema.StringAttribute{
						Required: true,
						Description: "Splunk On-Call routing key that " +
							"selects the escalation policy (Settings > " +
							"Routing Keys).",
					},
					"send_resolved": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
						Description: "Send notifications when incident is resolved.",
					},
				},
			},
		},
	}
}
