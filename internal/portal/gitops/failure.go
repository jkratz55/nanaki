package gitops

import "errors"

// failure is the reason why a change request cannot succeed, however often it is tried.
// Every other error is taken for one that passes.
type failure struct {
	code    string // for programs
	message string // for people
}

// Error returns what is stored in the change request.
func (f failure) Error() string { return f.code + ": " + f.message }

// errLost means that the change request does not belong to this replica any more.
var errLost = errors.New("somebody else has taken over the change request")
