// Package snapshot carries the same compressed edition as the static site.
package snapshot

import "embed"

// ReviewedManifest pins the entire manifest, including the compressed
// digest. TestFullEdition validates every area before this can ship.
const ReviewedManifest = "4b6dfd8ca914246699b4a9a731a46e5a8d0b26726c2f6773052772ee9a82acbe"

// Files contains no government spreadsheets or row-level records.
//
//go:embed data
var Files embed.FS
