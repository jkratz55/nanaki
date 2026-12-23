package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
)

// Error is a request that the Portal has refused.
type Error struct {
	Status int // of HTTP
	apiclient.ErrorDetail
}

// Error returns what the Portal says to the user.
func (e *Error) Error() string {
	return e.Message
}

// CodeOf returns the code with which the Portal has refused a request, or "" if err is
// something else.
func CodeOf(err error) apiclient.ErrorCode {
	var refused *Error
	if errors.As(err, &refused) {
		return refused.Code
	}
	return ""
}

// IsTransient reports whether the same request may well succeed a moment later, because the
// Portal could not be reached or has a problem of its own.
func IsTransient(err error) bool {
	var refused *Error
	if errors.As(err, &refused) {
		return refused.Status >= http.StatusInternalServerError || refused.Status == http.StatusTooManyRequests
	}
	var strange *strangeAnswerError
	if errors.As(err, &strange) {
		return strange.status >= http.StatusInternalServerError
	}
	var unreachable *url.Error
	return errors.As(err, &unreachable)
}

// strangeAnswerError is an answer that does not look like one of the Portal's, for example
// because a gateway has given it.
type strangeAnswerError struct {
	status int
	text   string
}

// Error describes the answer.
func (e *strangeAnswerError) Error() string {
	return fmt.Sprintf("the server answered %s, which Nanaki would not do: is this the address of the Portal?", e.text)
}

func newError(response *http.Response, body []byte) error {
	var answer apiclient.ErrorResponse
	if json.Unmarshal(body, &answer) != nil || answer.Error.Code == "" {
		return &strangeAnswerError{status: response.StatusCode, text: response.Status}
	}
	return &Error{Status: response.StatusCode, ErrorDetail: answer.Error}
}
