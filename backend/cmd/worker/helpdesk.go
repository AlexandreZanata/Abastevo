package main

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	evidencemedia "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
	helpdeskpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters"
	helpdeskjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters/jobs"
	helpdeskapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// registerHelpdesk adds the processing of help report attachments and the
// retention of reports (B-BR-HELP, ADR-035). Retention also runs without
// private storage, so that reports and codes still end on time.
func registerHelpdesk(handlers map[string]jobs.Handler, cfg config.Config, raw *pgxpool.Pool) {
	store := helpdeskpg.Store{Pool: raw}
	var objects helpdeskapp.Objects
	if cfg.R2 != nil {
		objects = helpdeskpg.Objects{Config: cfg.R2}
	}
	handlers[helpdeskapp.ProcessKind] = helpdeskjobs.Process{Processor: helpdeskapp.Processor{
		Store: store, Objects: objects, Clock: time.Now, Compact: strongCompression(cfg, evidencemedia.CompactHelpPicture),
	}}
	handlers[helpdeskapp.SweepKind] = helpdeskjobs.Sweep{Sweeper: helpdeskapp.Sweeper{Store: store, Objects: objects, Clock: time.Now}}
}
