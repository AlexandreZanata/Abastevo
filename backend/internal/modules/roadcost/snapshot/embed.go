// Package snapshot carries the reviewed road-costs data prepared by
// tools/station-prep. Replace the files together with their manifest: the
// service refuses to start when a digest differs.
package snapshot

import "embed"

// Files holds the JSON catalogs, the driving graph and the manifest.
//
//go:embed *.json road-graph.bin
var Files embed.FS
