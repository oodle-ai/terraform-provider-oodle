package oodlehttp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	jsoniter "github.com/json-iterator/go"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
)

const apiBasePath = "%v/v1/api/instance/%v/"

// ModelClient is a client is used to access and update models from Oodle APIs.
type ModelClient[T clientmodels.ClientModel] struct {
	*OodleApiClient
	resourcePath string
	nilVal       T
	modelCreator func() T
}

// NewModelClient creates a new model client.
func NewModelClient[T clientmodels.ClientModel](
	client *OodleApiClient,
	resourcePath string,
	modelCreator func() T,
) *ModelClient[T] {
	return &ModelClient[T]{
		OodleApiClient: client,
		resourcePath:   resourcePath,
		modelCreator:   modelCreator,
	}
}

func (c *ModelClient[T]) Get(ctx context.Context, id string) (T, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		fmt.Sprintf(apiBasePath+c.resourcePath+"/%s", c.DeploymentUrl, c.Instance, id),
		nil,
	)
	if err != nil {
		return c.nilVal, err
	}

	req.Header = c.Headers
	resp, err := c.HttpClient.Do(req)
	if err != nil {
		return c.nilVal, err
	}

	defer resp.Body.Close()
	model := c.modelCreator()
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return c.nilVal, err
	}
	if resp.StatusCode == http.StatusNotFound {
		// Reported distinctly so a resource can treat an object
		// deleted outside Terraform as gone rather than as a failure.
		return c.nilVal, ErrNotFound
	}

	if resp.StatusCode != http.StatusOK {
		return c.nilVal, fmt.Errorf("failed to get model %T: %v, body: %v", c.nilVal, resp.Status, string(bodyBytes))
	}

	if err = jsoniter.Unmarshal(bodyBytes, model); err != nil {
		return c.nilVal, err
	}

	return model, nil
}

func (c *ModelClient[T]) Delete(ctx context.Context, id string) error {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodDelete,
		fmt.Sprintf(apiBasePath+c.resourcePath+"/%s", c.DeploymentUrl, c.Instance, id),
		nil,
	)
	if err != nil {
		return err
	}

	req.Header = c.Headers
	resp, err := c.HttpClient.Do(req)
	if err != nil {
		return err
	}

	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("failed to delete model %T: %v, body: %v", c.nilVal, resp.Status, string(bodyBytes))
	}

	return nil
}

func (c *ModelClient[T]) Create(ctx context.Context, model T) (T, error) {
	reqBody, err := jsoniter.Marshal(model)
	if err != nil {
		return c.nilVal, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		fmt.Sprintf(apiBasePath+c.resourcePath, c.DeploymentUrl, c.Instance),
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return c.nilVal, err
	}

	req.Header = c.Headers
	resp, err := c.HttpClient.Do(req)
	if err != nil {
		return c.nilVal, err
	}

	defer resp.Body.Close()
	resModel := c.modelCreator()
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return c.nilVal, err
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return c.nilVal, &StatusError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("failed to create model %T: %v, body: %v", c.nilVal, resp.Status, string(bodyBytes)),
		}
	}

	if err = jsoniter.Unmarshal(bodyBytes, resModel); err != nil {
		return c.nilVal, err
	}

	return resModel, nil
}

func (c *ModelClient[T]) List(ctx context.Context) ([]T, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		fmt.Sprintf(apiBasePath+c.resourcePath, c.DeploymentUrl, c.Instance),
		nil,
	)
	if err != nil {
		return nil, err
	}

	req.Header = c.Headers
	resp, err := c.HttpClient.Do(req)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to list models %T: %v, body: %v", c.nilVal, resp.Status, string(bodyBytes))
	}

	var models []T
	if err = jsoniter.Unmarshal(bodyBytes, &models); err != nil {
		return nil, err
	}

	return models, nil
}

func (c *ModelClient[T]) Update(ctx context.Context, model T) (T, error) {
	reqBody, err := jsoniter.Marshal(model)
	if err != nil {
		return c.nilVal, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPut,
		fmt.Sprintf(apiBasePath+c.resourcePath+"/%s", c.DeploymentUrl, c.Instance, model.GetID()),
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return c.nilVal, err
	}

	req.Header = c.Headers
	resp, err := c.HttpClient.Do(req)
	if err != nil {
		return c.nilVal, err
	}

	defer resp.Body.Close()
	resModel := c.modelCreator()
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return c.nilVal, err
	}

	if resp.StatusCode != http.StatusOK {
		return c.nilVal, fmt.Errorf("failed to update model %T: %v, body: %v", c.nilVal, resp.Status, string(bodyBytes))
	}

	if err = jsoniter.Unmarshal(bodyBytes, resModel); err != nil {
		return c.nilVal, err
	}

	return resModel, nil
}
