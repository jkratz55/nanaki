package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/buildinfo"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/internal/cli/session"
	"github.com/jkratz55/nanaki/internal/cli/settings"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/outbound"
	"github.com/jkratz55/nanaki/internal/secret"
)

// The environment variables that replace what is stored (SPEC §16.1).
const (
	envServer  = "NANAKI_SERVER"
	envToken   = "NANAKI_TOKEN"
	envContext = "NANAKI_CONTEXT"
)

// requestTimeout is longer than the longest time that the Portal takes on purpose.
const requestTimeout = time.Minute

// app is what all commands share: the streams, the global flags and the way to the Portal.
type app struct {
	in          *lineReader
	out, errOut io.Writer

	format      output.Format
	contextName string
	noColor     bool
	debug       bool

	isRunning bool // whether the command was called correctly and has begun

	poll   time.Duration // between two looks, for commands that wait
	settle time.Duration // see Surroundings
}

// target is the Portal that a command is about.
type target struct {
	server string
	// context is empty if the server comes from the environment and has none.
	context string
	// hasContext is whether there is such a context already.
	hasContext bool
}

// note tells the user something that is not part of the result.
func (a *app) note(format string, arguments ...any) {
	_, _ = fmt.Fprintln(a.errOut, output.Clean(fmt.Sprintf(format, arguments...)))
}

// print writes the result of a command: the Portal's own answer, or what describe makes
// of it for people.
func (a *app) print(raw json.RawMessage, describe func(printer *output.Printer)) error {
	printer := output.NewPrinter(a.out, a.hasColor())
	if a.format == output.FormatTable {
		describe(printer)
	} else {
		printer.Document(a.format, raw)
	}
	return printer.Err()
}

func (a *app) hasColor() bool {
	return !a.noColor && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && isTerminal(a.out)
}

// target finds out which Portal is meant. $NANAKI_SERVER wins over all contexts. Nothing is
// ever sent to it with the tokens for another server.
func (a *app) target(config settings.Config) (target, error) {
	name := cmp.Or(a.contextName, os.Getenv(envContext))
	context, found := config.Context(cmp.Or(name, config.CurrentContext))
	if name != "" && !found {
		return target{}, &usageError{reason: fmt.Sprintf("there is no context %q", name)}
	}
	server := os.Getenv(envServer)
	if server == "" {
		if !found {
			return target{}, fmt.Errorf("%w: run \"nanaki login --server <address>\"", session.ErrNone)
		}
		return target{server: context.Server, context: context.Name, hasContext: true}, nil
	}
	server, err := settings.ParseServerURL(server)
	if err != nil {
		return target{}, &usageError{reason: envServer + ": " + err.Error()}
	}
	if name == "" || context.Server != server {
		context, found = config.ContextOf(server)
	}
	return target{server: server, context: context.Name, hasContext: found}, nil
}

// portal returns a client for the user who is signed in.
func (a *app) portal() (*portal.Client, error) {
	store, err := settings.Open()
	if err != nil {
		return nil, err
	}
	config, err := store.Config()
	if err != nil {
		return nil, err
	}
	target, err := a.target(config)
	if err != nil {
		return nil, err
	}
	httpClient, err := a.httpClient()
	if err != nil {
		return nil, err
	}
	var tokens portal.TokenSource = session.NewSource(store, target.context, httpClient)
	if token := os.Getenv(envToken); token != "" {
		tokens = fixedToken{secret.New(token)}
	} else if _, isSignedIn, err := store.Credentials(target.context); err != nil {
		return nil, err
	} else if !target.hasContext || !isSignedIn {
		return nil, fmt.Errorf("%w to %s: run \"nanaki login\"", session.ErrNone, target.server)
	}
	return portal.New(target.server, tokens, httpClient)
}

// httpClient returns the client for all requests, to the Portal and to the identity provider.
func (a *app) httpClient() (*http.Client, error) {
	httpClient, err := outbound.NewClient("", requestTimeout)
	if err != nil || !a.debug {
		return httpClient, err
	}
	logger, _, err := logging.New(logging.Config{
		Level: "debug", Format: logging.FormatConsole, Component: "cli", Version: buildinfo.Get().Version,
	})
	if err != nil {
		return nil, err
	}
	return portal.WithLogging(httpClient, logger.WithOptions(zap.WithCaller(false))), nil
}

// confirm asks a question and returns errDeclined unless the answer is yes.
func (a *app) confirm(ctx context.Context, question string) error {
	answer, err := a.ask(ctx, question+" [y/N] ")
	if err != nil {
		return err
	}
	switch strings.ToLower(answer) {
	case "y", "yes":
		return nil
	default:
		return errDeclined
	}
}

// confirmName asks the user to type the name of an instance, because the consequences are
// serious.
func (a *app) confirmName(ctx context.Context, consequences, name string) error {
	a.note("%s", consequences)
	answer, err := a.ask(ctx, fmt.Sprintf("Type %s to confirm: ", name))
	if err != nil {
		return err
	}
	if answer != name {
		return errDeclined
	}
	return nil
}

func (a *app) ask(ctx context.Context, prompt string) (string, error) {
	_, _ = fmt.Fprint(a.errOut, output.Clean(prompt))
	answer, err := a.in.line(ctx)
	if errors.Is(err, io.EOF) {
		_, _ = fmt.Fprintln(a.errOut)
		return "", fmt.Errorf("%w: use --yes if nobody can answer", errDeclined)
	}
	return strings.TrimSpace(answer), err
}

// fixedToken is a token from the environment.
type fixedToken struct {
	token secret.Value
}

// Token returns the token.
func (t fixedToken) Token(context.Context) (secret.Value, error) {
	return t.token, nil
}
