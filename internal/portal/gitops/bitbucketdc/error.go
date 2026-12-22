package bitbucketdc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

// Exceptions of Bitbucket, without their package, which has changed before.
const (
	exceptionDuplicate = "DuplicatePullRequestException"
	exceptionOutOfDate = "PullRequestOutOfDateException"
	exceptionUnknown   = "NoSuchPullRequestException"
)

// Error is an answer of Bitbucket that is not a success.
type Error struct {
	Status   int
	Messages []string // from Bitbucket, for people; empty if something else has answered

	exceptions []string
}

// newError reads the body of an answer.
func newError(status int, body []byte) *Error {
	var content struct {
		Errors []struct {
			Message       string `json:"message"`
			ExceptionName string `json:"exceptionName"`
		} `json:"errors"`
	}
	e := &Error{Status: status}
	if json.Unmarshal(body, &content) != nil {
		return e // For example the page of a proxy.
	}
	for _, detail := range content.Errors {
		if detail.Message != "" {
			e.Messages = append(e.Messages, detail.Message)
		}
		e.exceptions = append(e.exceptions, detail.ExceptionName[strings.LastIndex(detail.ExceptionName, ".")+1:])
	}
	return e
}

// Error implements error.
func (e *Error) Error() string {
	text := fmt.Sprintf("bitbucket answered %d %s", e.Status, http.StatusText(e.Status))
	if len(e.Messages) > 0 {
		text += ": " + strings.Join(e.Messages, "; ")
	}
	if e.Status == http.StatusUnauthorized {
		// Bitbucket does not tell the two apart.
		text += " (gitops.bitbucket.token is wrong or has expired, or its user lacks a permission)"
	}
	return text
}

// Is makes errors.Is find the errors that package gitops defines.
func (e *Error) Is(target error) bool {
	switch target {
	case gitops.ErrOutOfDate:
		return e.has(exceptionOutOfDate)
	case gitops.ErrUnknownPullRequest:
		return e.has(exceptionUnknown)
	default:
		return false
	}
}

func (e *Error) has(exception string) bool {
	return slices.Contains(e.exceptions, exception)
}
