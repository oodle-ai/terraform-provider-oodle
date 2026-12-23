package oodlehttp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
)

const (
	slosResourcePath           = "slos"
	sloCorrectionsResourcePath = "slo-corrections"

	sloCreateAttempts = 4
)

// SLOClient reads and writes SLOs.
type SLOClient struct {
	*ModelClient[*clientmodels.SLOEnvelope]

	// retryDelay is the wait before the second attempt. Each later wait is
	// two times longer.
	retryDelay time.Duration
}

// NewSLOClient creates a new SLO client.
func NewSLOClient(client *OodleApiClient) *SLOClient {
	return &SLOClient{
		ModelClient: NewModelClient[*clientmodels.SLOEnvelope](
			client,
			slosResourcePath,
			func() *clientmodels.SLOEnvelope { return &clientmodels.SLOEnvelope{} },
		),
		retryDelay: time.Second,
	}
}

// Create creates an SLO, and tries again after a failure that can pass.
//
// All attempts have the same request ID. When the server made the SLO and
// only its answer was lost, the next attempt finds that SLO. Without the ID,
// it would make a second one that Terraform does not know.
func (c *SLOClient) Create(
	ctx context.Context,
	envelope *clientmodels.SLOEnvelope,
) (*clientmodels.SLOEnvelope, error) {
	request := *envelope
	request.RequestID = uuid.NewString()

	return createWithRetry(ctx, c.retryDelay, func() (*clientmodels.SLOEnvelope, error) {
		return c.ModelClient.Create(ctx, &request)
	})
}

// createWithRetry tries a create again after a failure that can pass. Each
// attempt must send the same request ID.
func createWithRetry[T any](ctx context.Context, delay time.Duration, create func() (T, error)) (T, error) {
	for attempt := 1; ; attempt++ {
		created, err := create()
		if err == nil || attempt == sloCreateAttempts || !canRetry(err) {
			return created, err
		}

		select {
		case <-ctx.Done():
			return created, err
		case <-time.After(delay):
		}
		delay *= 2
	}
}

// canRetry tells whether the same request can succeed later. An error with
// no status is a lost connection or an answer that was cut.
func canRetry(err error) bool {
	var status *StatusError
	if !errors.As(err, &status) {
		return true
	}

	return status.StatusCode == http.StatusTooManyRequests ||
		status.StatusCode >= http.StatusInternalServerError
}

// SLOCorrectionClient reads and writes the corrections of SLOs.
type SLOCorrectionClient struct {
	*ModelClient[*clientmodels.SLOCorrectionEnvelope]

	retryDelay time.Duration
}

// NewSLOCorrectionClient creates a client for the corrections of SLOs.
func NewSLOCorrectionClient(client *OodleApiClient) *SLOCorrectionClient {
	return &SLOCorrectionClient{
		ModelClient: NewModelClient[*clientmodels.SLOCorrectionEnvelope](
			client,
			sloCorrectionsResourcePath,
			func() *clientmodels.SLOCorrectionEnvelope { return &clientmodels.SLOCorrectionEnvelope{} },
		),
		retryDelay: time.Second,
	}
}

// Create creates a correction. As for an SLO, a second attempt finds the
// correction of the first one by its request ID.
func (c *SLOCorrectionClient) Create(
	ctx context.Context,
	envelope *clientmodels.SLOCorrectionEnvelope,
) (*clientmodels.SLOCorrectionEnvelope, error) {
	request := *envelope
	request.RequestID = uuid.NewString()

	return createWithRetry(ctx, c.retryDelay, func() (*clientmodels.SLOCorrectionEnvelope, error) {
		return c.ModelClient.Create(ctx, &request)
	})
}
