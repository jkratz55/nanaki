// Package dragonfly has the commands with which Nanaki changes a running
// Dragonfly server. Reading works as it does with Redis, through package
// redisconn.
//
// Nanaki uses the admin port, which only it and the operator can reach. It wants
// no password and keeps working while clients are locked out.
package dragonfly
