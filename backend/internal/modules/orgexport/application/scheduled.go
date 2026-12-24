package application

import (
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// Retaining returns the same request with a shorter or longer file life, within
// the registered bounds. A scheduled report keeps its file for one day.
func (c Command) Retaining(retention time.Duration) (Command, error) {
	if !c.Valid() || !domain.ValidRetention(retention) {
		return Command{}, domain.ErrInvalid
	}
	c.retention = retention
	return c, nil
}
