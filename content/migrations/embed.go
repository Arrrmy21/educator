// Package migrations embeds the Content Service SQL migrations into the binary,
// so the runtime image needs no migration files on disk.
package migrations

import "embed"

// FS holds the golang-migrate files (<version>_<name>.up.sql / .down.sql).
//
//go:embed *.sql
var FS embed.FS
