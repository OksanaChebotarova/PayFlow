// Package migrations embeds the goose SQL migrations so tests (and any
// binary that needs it) apply exactly the files in this directory.
// Create a new one with: goose -dir migrations create <name> sql
package migrations

import "embed"

// FS holds every *.sql migration in this directory.
//
//go:embed *.sql
var FS embed.FS
