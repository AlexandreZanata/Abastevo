// Package snapshot carries the reviewed road-costs data prepared by
// tools/station-prep. Replace the files together with their manifest: the
// service refuses to start when a digest differs.
package snapshot

import "embed"

// Files holds the JSON catalogs, the driving graph and the manifest.
//
//go:embed *.json road-graph.bin
var Files embed.FS

// Dated holds only the files that say from when each table is, for a program that
// serves no road costs.
//
//go:embed energy*.json freight-floor.json manifest.json motor-oils.json tolls.json vehicles.json
var Dated embed.FS
