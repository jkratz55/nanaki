package keyvault

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/runtime"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"

	"github.com/jkratz55/nanaki/internal/secret"
)

// Reasons why Key Vault did not do what it was asked.
const (
	// ReasonRestoring means that the secret had been deleted and is being restored.
	// That takes a while and is not an error.
	ReasonRestoring = "RestoringDeletedSecret"
	// ReasonOwnedByOther means that the secret is not that of an instance of this cluster.
	ReasonOwnedByOther         = "SecretOwnedByOther"
	ReasonForbidden            = "Forbidden"
	ReasonAuthenticationFailed = "AuthenticationFailed"
	ReasonThrottled            = "Throttled"
	ReasonRequestFailed        = "RequestFailed"
)

// maxMessageLength keeps messages well below the 1024 characters of an event.
const maxMessageLength = 500

// Failure says why Key Vault did not do what it was asked.
type Failure struct {
	Reason  string
	Message string
}

func (f *Failure) Error() string { return f.Message }

// failureOf turns an error of the Azure SDK, whose own text is a page long, into a
// Failure. A server may repeat what it was sent, so hidden is removed from the text.
func failureOf(err error, hidden secret.Value) *Failure {
	reason, message := explain(err)
	message = hidden.HideIn(errors.New(message)).Error()
	if len(message) > maxMessageLength {
		message = strings.ToValidUTF8(message[:maxMessageLength], "") + "…"
	}
	return &Failure{reason, message}
}

func explain(err error) (reason, message string) {
	if failure, ok := errors.AsType[*Failure](err); ok {
		return failure.Reason, failure.Message
	}
	if refused, ok := errors.AsType[*azidentity.AuthenticationFailedError](err); ok {
		return ReasonAuthenticationFailed, "Microsoft Entra ID refused the Controller's identity: " +
			cmp.Or(explanation(refused.RawResponse), firstLine(refused.Error()))
	}
	response, ok := errors.AsType[*azcore.ResponseError](err)
	if !ok {
		return ReasonRequestFailed, "could not reach Key Vault: " + firstLine(err.Error())
	}
	message = fmt.Sprintf("Key Vault answered %d: %s", response.StatusCode,
		cmp.Or(explanation(response.RawResponse), response.ErrorCode, http.StatusText(response.StatusCode)))
	switch response.StatusCode {
	case http.StatusUnauthorized:
		return ReasonAuthenticationFailed, message
	case http.StatusForbidden:
		return ReasonForbidden, message + " (the Controller's identity needs the role Key Vault Secrets Officer, " +
			"and the vault's firewall must admit the cluster)"
	case http.StatusTooManyRequests:
		return ReasonThrottled, message
	default:
		return ReasonRequestFailed, message
	}
}

// hasStatus reports whether err is an answer with the given HTTP status.
func hasStatus(err error, status int) bool {
	response, ok := errors.AsType[*azcore.ResponseError](err)
	return ok && response.StatusCode == status
}

// explanation extracts the message from the body of an answer. Key Vault and Entra
// ID describe errors differently.
func explanation(response *http.Response) string {
	if response == nil {
		return ""
	}
	body, err := runtime.Payload(response)
	if err != nil {
		return ""
	}
	var vault struct {
		Error struct {
			Message string `json:"message"`
			Inner   struct {
				Code string `json:"code"`
			} `json:"innererror"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &vault) == nil && vault.Error.Message != "" {
		return strings.TrimPrefix(vault.Error.Inner.Code+": ", ": ") + firstLine(vault.Error.Message)
	}
	var entra struct {
		Description string `json:"error_description"`
	}
	if json.Unmarshal(body, &entra) == nil {
		return firstLine(entra.Description)
	}
	return ""
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}
