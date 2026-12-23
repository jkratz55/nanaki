package stack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// launcher runs a program that ends together with the tests, even if these crash: standard input
// is a pipe that closes then.
const launcher = `exec 3<&0; (cat <&3 > /dev/null; kill -TERM $$ 2> /dev/null) & exec "$@" < /dev/null 3<&-`

// process is a program that runs next to the tests and writes its log to a file.
type process struct {
	command  *exec.Cmd
	lifeline io.Closer
	done     chan struct{} // closed when it has ended
}

// startProcess runs a program in the root of the repository. The log is added to what is
// there, because some programs are started several times.
func startProcess(directory, name string, environment []string, program string, arguments ...string) (*process, error) {
	log, err := os.OpenFile(filepath.Join(directory, "logs", name+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // Below the directory of the tests.
	if err != nil {
		return nil, fmt.Errorf("open the log of %s: %w", name, err)
	}
	command := exec.Command("sh", append([]string{"-c", launcher, name, program}, arguments...)...) //nolint:gosec // The tests say what to run.
	command.Dir = filepath.Dir(directory)
	command.Env = append(os.Environ(), environment...)
	command.Stdout, command.Stderr = log, log
	lifeline, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := errors.Join(command.Start(), log.Close()); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	p := &process{command: command, lifeline: lifeline, done: make(chan struct{})}
	go func() {
		_ = command.Wait() // How it has ended is in the log.
		close(p.done)
	}()
	return p, nil
}

func (p *process) hasEnded() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// stop lets the program end properly, but not for ever.
func (p *process) stop() {
	_ = p.lifeline.Close() // It may have ended already.
	select {
	case <-p.done:
	case <-time.After(45 * time.Second):
		p.kill()
	}
}

// kill ends the program without giving it a chance to do anything.
func (p *process) kill() {
	_ = p.command.Process.Kill()
	<-p.done
}

// runProgram runs a program to its end and returns what it has written to standard output.
func runProgram(ctx context.Context, directory string, environment []string, input, program string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, program, arguments...) //nolint:gosec // The tests say what to run.
	command.Dir = directory
	command.Env = append(os.Environ(), environment...)
	var output, complaint bytes.Buffer
	command.Stdin, command.Stdout, command.Stderr = strings.NewReader(input), &output, &complaint
	if err := command.Run(); err != nil {
		return output.String(), fmt.Errorf("%s: %w: %s", filepath.Base(program), err, strings.TrimSpace(complaint.String()))
	}
	return output.String(), nil
}
