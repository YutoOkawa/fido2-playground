package migrations

import "embed"

// Files embeds ordered SQL migration files (*.sql) for PostgreSQL schema initialization.
//
//go:embed *.sql
var Files embed.FS
