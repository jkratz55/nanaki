//go:build !embedweb

package web

import "embed"

// Dist is empty in builds without the tag embedweb. The Portal then serves no web
// application, and developers run the Vite server instead (SPEC §19.6).
var Dist embed.FS
