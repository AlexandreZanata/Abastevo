// Package roles embeds the runtime grants of this release, so that the
// migration job can add them without a manual step (EDR-411).
package roles

import _ "embed"

// RuntimeGrants holds only GRANT statements for the schema version in its
// header. The complete converging script is infra/db/runtime-role.sql.
//
//go:embed runtime-grants.sql
var RuntimeGrants string
