// Package db embeds the SQL migrations so the migrate command can apply them
// without psql or the source tree.
package db

import "embed"

// Migrations holds db/migrations/*.sql, applied in file-name order.
//
//go:embed migrations/*.sql
var Migrations embed.FS
