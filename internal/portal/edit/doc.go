// Package edit applies what a request wants to a row of the database, and notes along
// the way what that changes, for the audit log, and what is wrong with it.
//
// A value that is not mentioned stays as it is. When something is created, it starts
// from its defaults, so that creating and changing it can share their code.
package edit
