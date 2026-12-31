// Package roles embeds the runtime grants of this release, so that the
// migration job can apply them without a manual step (B-BR-EMP-671).
package roles

import _ "embed"

// RuntimeGrants holds only GRANT statements for the schema version in its
// header. The complete converging script is infra/db/runtime-role.sql.
//
//go:embed runtime-grants.sql
var RuntimeGrants string

// ServedGrants holds, in the same form, what the releases published before
// runtime_grant_lists existed ask for.
//
//go:embed runtime-grants-served.sql
var ServedGrants string
