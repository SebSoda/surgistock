// Package migrations embebe las migraciones SQL para que el binario sea autónomo.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
