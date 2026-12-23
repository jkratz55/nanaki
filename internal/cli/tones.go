package cli

import (
	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
)

// The statuses are written as the API calls them, because --status expects the same words.

func instanceStatus(status apiclient.InstanceStatus) output.Cell {
	tones := map[apiclient.InstanceStatus]output.Tone{
		apiclient.InstanceStatusReady:        output.ToneGood,
		apiclient.InstanceStatusRequested:    output.ToneBusy,
		apiclient.InstanceStatusProvisioning: output.ToneBusy,
		apiclient.InstanceStatusUpdating:     output.ToneBusy,
		apiclient.InstanceStatusDeleting:     output.ToneBusy,
		apiclient.InstanceStatusDegraded:     output.ToneWarn,
		apiclient.InstanceStatusMissing:      output.ToneWarn,
		apiclient.InstanceStatusFailed:       output.ToneBad,
		apiclient.InstanceStatusRejected:     output.ToneBad,
		apiclient.InstanceStatusDeleted:      output.ToneMuted,
	}
	return output.Cell{Text: string(status), Tone: tones[status]}
}

func changeStatus(status apiclient.ChangeRequestStatus) output.Cell {
	tones := map[apiclient.ChangeRequestStatus]output.Tone{
		apiclient.ChangeRequestStatusApplied:          output.ToneGood,
		apiclient.ChangeRequestStatusPending:          output.ToneBusy,
		apiclient.ChangeRequestStatusPrOpen:           output.ToneBusy,
		apiclient.ChangeRequestStatusMerged:           output.ToneBusy,
		apiclient.ChangeRequestStatusAwaitingApproval: output.ToneWarn,
		apiclient.ChangeRequestStatusDeclined:         output.ToneBad,
		apiclient.ChangeRequestStatusFailed:           output.ToneBad,
		apiclient.ChangeRequestStatusCancelled:        output.ToneMuted,
		apiclient.ChangeRequestStatusSuperseded:       output.ToneMuted,
	}
	return output.Cell{Text: string(status), Tone: tones[status]}
}

func operationStatus(status apiclient.OperationStatus) output.Cell {
	switch status {
	case apiclient.OperationStatusSucceeded:
		return output.Cell{Text: string(status), Tone: output.ToneGood}
	case apiclient.OperationStatusFailed, apiclient.OperationStatusTimedOut:
		return output.Cell{Text: string(status), Tone: output.ToneBad}
	default:
		return output.Cell{Text: string(status), Tone: output.ToneBusy}
	}
}
