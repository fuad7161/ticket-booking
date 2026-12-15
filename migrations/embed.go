// Package migrations embeds the goose SQL migrations into the binary.
//
// Rules: migrations are forward-only in production, and each one must be
// safe to run while the previous app version is still serving traffic.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
