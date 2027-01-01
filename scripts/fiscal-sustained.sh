#!/usr/bin/env bash
# B-BR-FIS-285. Opt-in local proxy test. Use only a disposable loopback
# PostGIS installation configured like the backend integration tests.
set -euo pipefail
cd "$(dirname "$0")/../backend"
: "${ANPFUEL_TEST_DATABASE_URL:?set the disposable loopback database privately}"
export GOMAXPROCS="${GOMAXPROCS:-4}"
go test -count=1 -v -tags=integration,fiscalload -run '^TestFiscal(ProbeAccounting|Sustained)$' ./internal/modules/organization/adapters
