package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jkratz55/nanaki/internal/buildinfo"
	"github.com/jkratz55/nanaki/internal/cli/output"
)

// Surroundings are what a command reads from and writes to.
type Surroundings struct {
	In       io.Reader
	Out, Err io.Writer

	// PollInterval is how often a command that waits looks whether something has happened.
	PollInterval time.Duration
	// SettleTime is how long a changed Dragonfly instance has to stay ready. Its operator does
	// not say whether it has noticed a change, so at first the instance looks as it did before.
	// The Controller does say so for Redis, and the Portal takes that into account (SPEC §13.6.5).
	SettleTime time.Duration
}

// InTerminal returns the surroundings of a command that somebody has entered.
func InTerminal() Surroundings {
	return Surroundings{
		In: os.Stdin, Out: os.Stdout, Err: os.Stderr, PollInterval: 2 * time.Second, SettleTime: 20 * time.Second,
	}
}

// Run runs one command and returns the exit code of the process (SPEC §16.3).
func Run(ctx context.Context, arguments []string, around Surroundings) int {
	a := &app{
		in: newLineReader(around.In), out: around.Out, errOut: around.Err, format: output.FormatTable,
		poll: around.PollInterval, settle: around.SettleTime,
	}
	root := newRootCommand(a) //nolint:contextcheck // The commands get the context when they run.
	root.SetArgs(arguments)
	command, err := root.ExecuteContextC(ctx)
	if err != nil && !a.isRunning { // cobra's own errors are about how the command was called.
		err = &usageError{reason: err.Error(), command: command.CommandPath()}
	}
	if err != nil {
		printError(a, err)
	}
	return exitCodeOf(err)
}

func newRootCommand(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:   "nanaki",
		Short: "Provision and operate Redis and Dragonfly instances",
		Long: "nanaki is the command line client of the Nanaki portal.\n\n" +
			"Instances are named <environment>/<name>, or by their ID. The name alone is enough if you\n" +
			"can see only one instance with it.",
		Example:       "  nanaki login --server https://nanaki.example.com\n  nanaki instance list --env prod",
		Version:       buildinfo.Get().String(),
		SilenceUsage:  true, // Most errors are not about how the command was called.
		SilenceErrors: true, // Printed by run.
	}
	root.SetVersionTemplate("nanaki {{.Version}}\n")
	root.SetOut(a.out)
	root.SetErr(a.errOut)

	flags := root.PersistentFlags()
	flags.VarP(&a.format, "output", "o", "how results are written: "+strings.Join(output.Formats(), ", "))
	flags.StringVar(&a.contextName, "context", "", "use this context instead of the current one ($NANAKI_CONTEXT)")
	flags.BoolVar(&a.noColor, "no-color", false, "write without colors ($NO_COLOR)")
	flags.BoolVar(&a.debug, "debug", false, "log HTTP requests, without tokens and contents")
	completeWith(root, "output", output.Formats()...)

	instance := newInstanceCommand(a)
	list := newInstanceListCommand(a)
	list.Use, list.Aliases, list.Short = "ls", nil, "Short for instance list"
	root.AddCommand(
		newLoginCommand(a), newLogoutCommand(a), newWhoamiCommand(a), newContextCommand(a),
		newEnvironmentCommand(a), newVersionCommand(a), instance, list, newChangeCommand(a), newOperationCommand(a),
	)
	prepare(root, a)
	return root
}

// prepare completes all commands: it notes when one begins to run, and makes a command that
// only has others below it complain about one that does not exist.
func prepare(command *cobra.Command, a *app) {
	if command.RunE == nil {
		command.Args = cobra.ArbitraryArgs // Otherwise cobra would answer the root differently.
		command.RunE = func(command *cobra.Command, arguments []string) error {
			if len(arguments) > 0 {
				return &usageError{reason: fmt.Sprintf("unknown command %q", arguments[0]), command: command.CommandPath()}
			}
			return command.Help()
		}
	}
	runE := command.RunE
	command.RunE = func(command *cobra.Command, arguments []string) error {
		a.isRunning = true
		return runE(command, arguments)
	}
	for _, child := range command.Commands() {
		prepare(child, a)
	}
}

// completeWith tells the shell which values a flag can have.
func completeWith(command *cobra.Command, flag string, values ...string) {
	// It fails only if there is no such flag, which the tests would notice.
	_ = command.RegisterFlagCompletionFunc(flag, cobra.FixedCompletions(values, cobra.ShellCompDirectiveNoFileComp))
}

// isTerminal reports whether somebody sees what is written, rather than another program.
func isTerminal(out io.Writer) bool {
	file, isFile := out.(*os.File)
	return isFile && term.IsTerminal(int(file.Fd()))
}
