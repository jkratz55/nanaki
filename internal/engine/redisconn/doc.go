// Package redisconn talks to one Redis or Dragonfly server.
//
// Connections are opened for one purpose and closed again. There is no pool:
// servers change roles and drop their clients, and Nanaki sends few commands.
//
// What the package returns for display has credentials removed (SPEC §11.8.3).
package redisconn
