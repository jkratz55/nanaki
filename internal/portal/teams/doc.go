// Package teams manages teams, their members and the platform administrators
// (SPEC §14.8, §14.9).
//
// Like in package catalog, every change is a function that takes the caller's
// transaction, and who may do what is for the caller to check.
package teams
