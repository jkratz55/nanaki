package clitest

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jkratz55/nanaki/internal/cli"
)

// Terminal runs commands one after the other on behalf of the same user.
type Terminal struct {
	t *testing.T
	// SettleTime is passed on to the commands.
	SettleTime time.Duration
}

// Result is what a command has done.
type Result struct {
	Out, Err string
	Code     int
}

// NewTerminal returns a terminal whose user has never used the CLI.
func NewTerminal(t *testing.T) *Terminal {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, name := range []string{"NANAKI_SERVER", "NANAKI_TOKEN", "NANAKI_CONTEXT"} {
		t.Setenv(name, "")
	}
	return &Terminal{t: t}
}

// NewSignedInTerminal returns a terminal whose user has a token for a Portal.
func NewSignedInTerminal(t *testing.T, portal *Portal) *Terminal {
	t.Helper()
	terminal := NewTerminal(t)
	t.Setenv("NANAKI_SERVER", portal.URL())
	t.Setenv("NANAKI_TOKEN", Token)
	return terminal
}

// Run runs a command that nobody answers questions of.
func (r *Terminal) Run(arguments ...string) Result {
	r.t.Helper()
	return r.RunWithInput("", arguments...)
}

// RunWithInput runs a command for which the user types something.
func (r *Terminal) RunWithInput(input string, arguments ...string) Result {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.t.Context(), time.Minute)
	defer cancel()
	return r.RunWithContext(ctx, input, arguments...)
}

// RunWithContext runs a command that ctx can interrupt.
func (r *Terminal) RunWithContext(ctx context.Context, input string, arguments ...string) Result {
	r.t.Helper()
	var out, err bytes.Buffer
	code := cli.Run(ctx, arguments, cli.Surroundings{
		In: strings.NewReader(input), Out: &out, Err: &err, PollInterval: time.Millisecond, SettleTime: r.SettleTime,
	})
	return Result{Out: out.String(), Err: err.String(), Code: code}
}
