package cli

import (
	"fmt"
	"time"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
)

// describeResult writes what an operation that has succeeded has done or found out.
func describeResult(printer *output.Printer, operation apiclient.Operation) {
	if operation.Result == nil {
		return
	}
	text := ""
	var err error
	switch operation.Kind {
	case apiclient.OperationKindRestart:
		var result apiclient.RestartResult
		result, err = operation.Result.AsRestartResult()
		text = fmt.Sprintf("%s replaced in %s.", output.Count(int64(result.PodsRestarted), "pod"),
			output.Duration(time.Duration(result.DurationSeconds)*time.Second))
	case apiclient.OperationKindFlush:
		var result apiclient.FlushResult
		result, err = operation.Result.AsFlushResult()
		what := "All databases are"
		if result.DB != nil {
			what = fmt.Sprintf("Database %d is", *result.DB)
		}
		were := "were"
		if result.KeysBefore == 1 {
			were = "was"
		}
		text = fmt.Sprintf("%s empty. There %s %s before.", what, were, output.Count(result.KeysBefore, "key"))
	case apiclient.OperationKindRotateCredentials:
		var result apiclient.RotateCredentialsResult
		result, err = operation.Result.AsRotateCredentialsResult()
		text = describeRotation(result)
	case apiclient.OperationKindDiagnostic:
		describeDiagnostic(printer, *operation.Result)
		return
	default:
		text = "Done."
	}
	if err != nil {
		text = "Done, but this version of nanaki does not understand the result. Use -o json to see it."
	}
	printer.Line(text)
}

func describeRotation(result apiclient.RotateCredentialsResult) string {
	text := fmt.Sprintf("Version %d of the password is in use.", result.PasswordVersion)
	if result.FinalizeAfter == nil {
		text += " The previous one no longer works for new connections."
	} else {
		text += " The previous one works until " + output.Time(result.FinalizeAfter) + "."
	}
	if result.KeyVaultSynced {
		text += " Azure Key Vault has the new one."
	}
	return text
}
