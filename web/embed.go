//go:build embedweb

package web

import "embed"

// Dist contains the directory dist, which "npm run build" writes.
//
//go:embed all:dist
var Dist embed.FS
