package cli_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

var (
	changePath    = "/change-requests/" + clitest.ChangeID.String()
	operationPath = "/operations/" + clitest.OperationID.String()
)

// oneAfterTheOther answers with the next content each time, and with the last one for ever.
func oneAfterTheOther[T any](contents ...T) clitest.Handler {
	next := 0
	return func(clitest.Request) (int, any) {
		content := contents[min(next, len(contents)-1)]
		next++
		return 200, content
	}
}

// withoutTimes removes the time at the beginning of each line of progress.
func withoutTimes(t *testing.T, text string) string {
	t.Helper()
	return timePattern.ReplaceAllString(text, "")
}

func statuses(kind apiclient.ChangeRequestType, all ...apiclient.ChangeRequestStatus) clitest.Handler {
	changes := make([]apiclient.ChangeRequest, len(all))
	for i, status := range all {
		changes[i] = clitest.Change(clitest.Redis(), kind, status)
	}
	return oneAfterTheOther(changes...)
}

func instances(all ...apiclient.InstanceStatus) clitest.Handler {
	details := make([]apiclient.InstanceDetail, len(all))
	for i, status := range all {
		details[i] = clitest.Redis()
		details[i].Status = status
	}
	return oneAfterTheOther(details...)
}

func TestWaiter_UntilReady_TellsAboutEveryStep(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST /instances", 202, change(clitest.Redis(), "create"))
	portal.Handle("GET "+changePath, statuses("create", "pending", "pr_open", "awaiting_approval", "awaiting_approval", "merged", "applied"))
	portal.Handle("GET "+instancePath, instances("provisioning", "provisioning", "ready"))
	result := clitest.NewSignedInTerminal(t, portal).Run(create("redis", "--wait")...)
	assert.Zero(t, result.Code, result.Err)
	assert.Equal(t, "Change request "+clitest.ChangeID.String()+`
Waiting for a pull request
Pull request open: https://git.example.com/pull-requests/412
Waiting for approval by Platform Engineering: https://git.example.com/pull-requests/412
Merged, waiting for the cluster
Applied
The instance is provisioning
The instance is ready.
`, withoutTimes(t, result.Err))
	assert.Contains(t, result.Out, "prod/orders")
}

func TestWaiter_UntilReady_EndsWithTheChange(t *testing.T) {
	for _, status := range []apiclient.ChangeRequestStatus{"declined", "cancelled", "failed", "superseded"} {
		portal := portalWith(t, clitest.Redis())
		portal.Answer("POST /instances", 202, change(clitest.Redis(), "create"))
		portal.Handle("GET "+changePath, statuses("create", "pending", status))
		result := clitest.NewSignedInTerminal(t, portal).Run(create("redis", "--wait")...)
		assert.Equal(t, 7, result.Code, status)
		assert.Contains(t, result.Err, "was not applied: it is "+string(status))
	}
}

func TestWaiter_UntilReady_GivesUp(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST /instances", 202, change(clitest.Redis(), "create"))
	portal.Handle("GET "+changePath, statuses("create", "awaiting_approval"))
	result := clitest.NewSignedInTerminal(t, portal).Run(create("redis", "--wait", "--timeout", "100ms")...)
	assert.Equal(t, 6, result.Code)
	assert.Contains(t, result.Err, "gave up waiting, but it goes on: nanaki instance get "+clitest.InstanceID.String())
}

func TestWaiter_UntilReady_SurvivesAnOutageOfThePortal(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST /instances", 202, change(clitest.Redis(), "create"))
	calls := 0
	portal.Handle("GET "+changePath, func(clitest.Request) (int, any) {
		if calls++; calls < 4 {
			return 500, clitest.Refusal("internal", "Something went wrong.")
		}
		return 200, clitest.Change(clitest.Redis(), "create", "applied")
	})
	terminal := clitest.NewSignedInTerminal(t, portal)
	result := terminal.Run(create("redis", "--wait")...)
	assert.Zero(t, result.Code, result.Err)
	assert.Contains(t, result.Err, "The Portal does not answer, trying again: Something went wrong.")

	portal.Refuse("GET "+changePath, 404, "not_found", "There is no such change request.")
	assert.Equal(t, 3, terminal.Run(create("redis", "--wait")...).Code, "but not everything is an outage")
}

func TestWaiter_UntilReady_LetsTheDragonflyOperatorNoticeAChange(t *testing.T) {
	const settle = 300 * time.Millisecond
	wait := func(handler clitest.Handler) (time.Duration, clitest.Result) {
		portal := changeable(t, clitest.Dragonfly())
		portal.Answer("GET "+changePath, 200, clitest.Change(clitest.Dragonfly(), "update", "applied"))
		terminal := clitest.NewSignedInTerminal(t, portal)
		terminal.SettleTime = settle
		lookedUp := false
		portal.Handle("GET "+instancePath, func(request clitest.Request) (int, any) {
			if !lookedUp { // To find out what there is to change.
				lookedUp = true
				return 200, clitest.Dragonfly()
			}
			return handler(request)
		})
		began := time.Now()
		result := terminal.Run(update("--shards", "8", "--yes", "--wait")...)
		return time.Since(began), result
	}

	duration, result := wait(instances("ready"))
	assert.Zero(t, result.Code, result.Err)
	assert.GreaterOrEqual(t, duration, settle, "it looks as it did before")

	duration, result = wait(instances("ready", "updating", "ready"))
	assert.Zero(t, result.Code, result.Err)
	assert.Less(t, duration, settle, "it has noticed")
	assert.Contains(t, result.Err, "The instance is updating")
}

func TestWaiter_UntilFinished(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("POST "+instancePath+"/operations", 202, clitest.Operation("restart", "queued", nil))
	running := clitest.Operation("restart", "running", nil)
	running.Progress = []apiclient.OperationProgress{{Message: "1/3 pods restarted"}, {Message: "2/3 pods restarted"}}
	done := clitest.Operation("restart", "succeeded", map[string]any{"podsRestarted": 3, "durationSeconds": 65})
	done.Progress = append(done.Progress, running.Progress...)
	done.Progress = append(done.Progress, apiclient.OperationProgress{Message: "3/3 pods restarted"})
	portal.Handle("GET "+operationPath, oneAfterTheOther(clitest.Operation("restart", "queued", nil), running, running, done))
	terminal := clitest.NewSignedInTerminal(t, portal)
	result := terminal.Run("instance", "restart", "orders", "--yes", "--wait")
	assert.Zero(t, result.Code, result.Err)
	assert.Equal(t, "3 pods replaced in 1m5s.\n", result.Out)
	assert.Equal(t, "1/3 pods restarted\n2/3 pods restarted\n3/3 pods restarted\n", withoutTimes(t, result.Err))

	for status, reason := range map[apiclient.OperationStatus]string{"failed": "restart failed: no master", "timed_out": "restart took too long: no master"} {
		failed := clitest.Operation("restart", status, nil)
		message := "no master"
		failed.ErrorMessage = &message
		portal.Answer("GET "+operationPath, 200, failed)
		result := terminal.Run("instance", "restart", "orders", "--yes", "--wait")
		assert.Equal(t, 7, result.Code)
		assert.Contains(t, result.Err, reason)
	}
}
