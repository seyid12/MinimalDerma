package migrations

import "embed"

// Files embeds all SQL migration files so the binary can optionally execute
// schema upgrades without external migration binaries.
//
//go:embed *.sql
var Files embed.FS
