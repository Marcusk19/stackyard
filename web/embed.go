// Package web holds the built browser app. Run `npm run build` after editing src.
package web

import "embed"

//go:embed dist
var Dist embed.FS
