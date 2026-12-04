package validatorutils

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/prometheus/common/model"
)

type durationValidator struct {
}

func NewDurationValidator() validator.String {
	return &durationValidator{}
}

var _ validator.String = (*durationValidator)(nil)

func (d durationValidator) Description(ctx context.Context) string {
	return "Validates that the string is a valid duration"
}

func (d durationValidator) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d durationValidator) ValidateString(ctx context.Context, request validator.StringRequest, response *validator.StringResponse) {
	if request.ConfigValue.IsNull() || request.ConfigValue.IsUnknown() {
		return
	}

	_, err := time.ParseDuration(request.ConfigValue.ValueString())
	if err != nil {
		response.Diagnostics.AddAttributeError(
			request.Path,
			"Invalid duration",
			fmt.Sprintf("The value %v is not a valid duration: %v", request.ConfigValue.String(), err))
	}

}

type promDurationValidator struct{}

// NewPromDurationValidator accepts the durations that the API reads as
// Prometheus durations, such as "30s", "4h" or "1d". Unlike Go
// durations, they have no fractions ("1.5h").
func NewPromDurationValidator() validator.String {
	return &promDurationValidator{}
}

var _ validator.String = (*promDurationValidator)(nil)

func (d promDurationValidator) Description(ctx context.Context) string {
	return "Validates that the string is a duration such as 30s, 5m, 4h or 1d"
}

func (d promDurationValidator) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d promDurationValidator) ValidateString(ctx context.Context, request validator.StringRequest, response *validator.StringResponse) {
	if request.ConfigValue.IsNull() || request.ConfigValue.IsUnknown() {
		return
	}

	if _, err := model.ParseDuration(request.ConfigValue.ValueString()); err != nil {
		response.Diagnostics.AddAttributeError(
			request.Path,
			"Invalid duration",
			fmt.Sprintf("The value %v is not a duration such as 30s, 5m, 4h or 1d: %v", request.ConfigValue.String(), err))
	}
}

func ShortDur(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = s[:len(s)-2]
	}
	if strings.HasSuffix(s, "h0m") {
		s = s[:len(s)-2]
	}
	return s
}
