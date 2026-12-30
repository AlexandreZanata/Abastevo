// Package snapshot carries the same compressed edition as the static site.
package snapshot

import "embed"

// Files contains no government spreadsheets or row-level records.
//
//go:embed data
var Files embed.FS
