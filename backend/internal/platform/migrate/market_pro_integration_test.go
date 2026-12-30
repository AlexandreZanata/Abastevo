//go:build integration

package migrate

import "testing"

func TestMarketProRecovery(t *testing.T) {
	pautaMigrationRecovery(t, "000530_market_pro.sql", "SELECT to_regclass('market_pro_orders') IS NULL AND to_regclass('market_pro_usage') IS NULL AND to_regprocedure('check_market_pro_on_exit()') IS NULL")
}
