package oodlehttp

import "errors"

// ErrNotFound reports that an object no longer exists.
//
// Resources translate it into "removed from state" rather than an
// error, so that an object deleted outside Terraform is recreated
// instead of wedging every subsequent plan.
var ErrNotFound = errors.New("not found")

// StatusError is an answer of the API with a status that is not a success.
// A caller that can safely send a request again uses it to tell a refusal
// from a failure that can pass.
type StatusError struct {
	StatusCode int
	Message    string
}

func (e *StatusError) Error() string {
	return e.Message
}
