package migrations

import "embed"

// Files contains the ordered SQL migrations applied by the server at startup.
//
//go:embed *.sql
var Files embed.FS
