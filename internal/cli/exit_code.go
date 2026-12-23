package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/internal/cli/session"
)

// The exit codes of SPEC §16.3. Scripts depend on them.
const (
	exitOK       = 0
	exitError    = 1
	exitUsage    = 2
	exitNotFound = 3
	exitDenied   = 4 // not signed in, or not allowed
	exitInvalid  = 5
	exitTooLate  = 6 // gave up waiting
	exitFailed   = 7 // what was waited for has failed
)

// errDeclined means that the user did not agree.
var errDeclined = errors.New("not confirmed, nothing was changed")

// usageError is a mistake in how a command was called.
type usageError struct {
	reason  string
	command string // whose help to read, or empty
}

// Error returns the reason.
func (e *usageError) Error() string {
	return e.reason
}

// notFoundError is a reference to something that does not exist, or that the user may not see.
type notFoundError struct {
	reason string
}

// Error returns the reason.
func (e *notFoundError) Error() string {
	return e.reason
}

// invalidError is a request of which the Portal has said beforehand that it would refuse it.
type invalidError struct {
	reason string
	fields []apiclient.FieldError
}

// Error returns the reason. The fields are printed separately.
func (e *invalidError) Error() string {
	return e.reason
}

// tooLateError is the end of the time for which a command waits.
type tooLateError struct {
	advice string // how to go on
}

// Error says that something may still happen.
func (e *tooLateError) Error() string {
	return "gave up waiting, but it goes on: " + e.advice
}

// failedError is a change or an operation that did not end well.
type failedError struct {
	reason string
}

// Error returns the reason.
func (e *failedError) Error() string {
	return e.reason
}

func exitCodeOf(err error) int {
	var (
		usage    *usageError
		notFound *notFoundError
		invalid  *invalidError
		tooLate  *tooLateError
		failed   *failedError
		refused  *portal.Error
	)
	switch {
	case err == nil:
		return exitOK
	case errors.As(err, &usage):
		return exitUsage
	case errors.As(err, &notFound):
		return exitNotFound
	case errors.As(err, &invalid):
		return exitInvalid
	case errors.As(err, &tooLate):
		return exitTooLate
	case errors.As(err, &failed):
		return exitFailed
	case errors.Is(err, session.ErrNone), errors.Is(err, session.ErrExpired), errors.Is(err, session.ErrRefused),
		errors.Is(err, session.ErrTooLate):
		return exitDenied
	case errors.As(err, &refused):
		return exitCodeOfRefusal(refused)
	default:
		return exitError
	}
}

func exitCodeOfRefusal(refused *portal.Error) int {
	switch refused.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return exitDenied
	case http.StatusNotFound:
		return exitNotFound
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		if refused.Code == apiclient.ErrorCodeNoCredentials { // Nothing is wrong with the request.
			return exitError
		}
		return exitInvalid
	default:
		return exitError
	}
}

// printError tells the user what went wrong and, if possible, what to do about it.
func printError(a *app, err error) {
	var (
		usage   *usageError
		invalid *invalidError
		refused *portal.Error
	)
	switch {
	case errors.Is(err, context.Canceled):
		a.note("Interrupted.")
	case errors.Is(err, session.ErrExpired):
		a.note("Session expired. Run \"nanaki login\".")
	case errors.As(err, &refused):
		a.note("Error: %s", refused)
		if refused.Fields != nil {
			printFields(a, *refused.Fields)
		}
		if refused.AgentErrorCode != nil {
			a.note("  reported by the Agent: %s", *refused.AgentErrorCode)
		}
		if refused.Code == apiclient.ErrorCodeUnauthenticated {
			a.note("Run \"nanaki login\" to sign in again.")
		}
		a.note("Request ID: %s", refused.RequestID)
	case errors.As(err, &invalid):
		a.note("Error: %s", invalid)
		printFields(a, invalid.fields)
	case errors.As(err, &usage):
		a.note("Error: %s", usage)
		if usage.command != "" {
			a.note("Run \"%s --help\" to see how it is used.", usage.command)
		}
	default:
		a.note("Error: %s", err)
	}
}

func printFields(a *app, fields []apiclient.FieldError) {
	for _, field := range fields {
		a.note("  %s", fmt.Sprintf("%s: %s", field.Field, field.Message))
	}
}
