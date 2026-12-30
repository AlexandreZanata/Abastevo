package enterprisesuite

import (
	"errors"

	trackingpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters"
	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	trippg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

var errTrackingComposition = errors.New("enterprisesuite: incomplete tracking job composition")

// TrackingHandlers composes processing (EMP-GPS-005, EDR-298), retention
// (EMP-GPS-011) and signal monitoring over the ordinary runtime pool.
func TrackingHandlers(o Options) ([]jobs.Handler, error) {
	if !o.Enabled {
		return nil, nil
	}
	if o.Pool == nil {
		return nil, errTrackingComposition
	}
	processor := &trackingpg.ProcessingStore{Pool: o.Pool, Trips: &trippg.Store{}, Session: &trackingpg.Store{}}
	retention := &trackingpg.RetentionPGStore{Pool: o.Pool}
	return []jobs.Handler{
		trackingpg.ProcessHandler{Processor: processor},
		trackingapp.RetentionHandler{Store: retention},
		trackingpg.SilenceHandler{Pool: o.Pool},
	}, nil
}
