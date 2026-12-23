package oodlehttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/rubrikinc/testwell/assert"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
)

// createWith runs one create against a server that gives the statuses in
// order, and returns the request IDs that the server got.
func createWith(t *testing.T, statuses ...int) ([]string, error) {
	t.Helper()
	var ids []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body clientmodels.SLOEnvelope
		assert.Nil(t, json.NewDecoder(r.Body).Decode(&body))
		status := statuses[min(len(ids), len(statuses)-1)]
		ids = append(ids, body.RequestID)
		if status == 0 {
			// The connection ends with no answer.
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"slo":{"id":"a","name":"n"}}`))
	}))
	defer server.Close()

	client := NewSLOClient(newTestOodleAPIClient(server))
	client.retryDelay = 0
	_, err := client.Create(context.Background(), &clientmodels.SLOEnvelope{SLO: &clientmodels.SLO{Name: "n"}})
	return ids, err
}

func TestSLOCreateTriesAgainWithTheSameRequestID(t *testing.T) {
	ids, err := createWith(t, 0, http.StatusBadGateway, http.StatusOK)
	assert.Nil(t, err)
	assert.Equal(t, len(ids), 3)
	assert.Nil(t, uuid.Validate(ids[0]))
	assert.Equal(t, ids[0], ids[1])
	assert.Equal(t, ids[0], ids[2])

	other, err := createWith(t, http.StatusOK)
	assert.Nil(t, err)
	assert.NotEqual(t, ids[0], other[0])
}

func TestSLOCreateDoesNotRepeatARefusedRequest(t *testing.T) {
	ids, err := createWith(t, http.StatusBadRequest)
	assert.NotNil(t, err)
	assert.Equal(t, len(ids), 1)
}

func TestSLOCreateStopsAfterTheLastAttempt(t *testing.T) {
	ids, err := createWith(t, http.StatusServiceUnavailable)
	assert.NotNil(t, err)
	assert.Equal(t, len(ids), sloCreateAttempts)
}

func TestSLOCorrectionCreateTriesAgainWithTheSameRequestID(t *testing.T) {
	var ids []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body clientmodels.SLOCorrectionEnvelope
		assert.Nil(t, json.NewDecoder(r.Body).Decode(&body))
		ids = append(ids, body.RequestID)
		if len(ids) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"correction":{"id":"c"}}`))
	}))
	defer server.Close()

	client := NewSLOCorrectionClient(newTestOodleAPIClient(server))
	client.retryDelay = 0
	created, err := client.Create(context.Background(),
		&clientmodels.SLOCorrectionEnvelope{Correction: &clientmodels.SLOCorrection{}})
	assert.Nil(t, err)
	assert.Equal(t, created.GetID(), "c")
	assert.Equal(t, len(ids), 2)
	assert.Nil(t, uuid.Validate(ids[0]))
	assert.Equal(t, ids[0], ids[1])
}
