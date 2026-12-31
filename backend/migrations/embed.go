// Package migrations embeds the SQL migration files for the server binary's
// migrate subcommand.
package migrations

import "embed"

// FS contains all goose SQL migration files in this directory.
//
//go:embed *.sql
var FS embed.FS
