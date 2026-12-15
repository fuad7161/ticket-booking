// Package web holds the UI: templ components (web/components) and static
// assets (web/static), which are embedded into the binary.
package web

import "embed"

// Static is served at /static/. Paths inside it start with "static/".
//
//go:embed static
var Static embed.FS
