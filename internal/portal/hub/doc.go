// Package hub is the Portal's end of the connections to the Agents (SPEC §12, §13.7).
//
// A Hub listens for Agents and has one session for each that is connected to this
// replica. The database says which connection is a cluster's current one, whichever
// replica has it. A session checks that regularly, and whenever something about its
// cluster changes, and ends if it was superseded or its token was revoked.
package hub
