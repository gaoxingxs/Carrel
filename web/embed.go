package webassets

import "embed"

// Dist holds the built web workbench (`cd web && npm run build`).
//
//go:embed all:dist
var Dist embed.FS
