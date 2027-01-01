package enterprisesuite

import (
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	fiscalpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
)

// fiscalArchiveFiles opens the archive prefix of the private bucket that the
// export files already use. Without storage it returns nil, and the archive
// lists its documents but opens none.
func fiscalArchiveFiles(o Options) (fiscal.ArchiveFiles, error) {
	if o.ExportStorage == nil {
		return nil, nil
	}
	// The export store owns the rule that this address is HTTPS.
	if _, err := exportpg.NewS3(*o.ExportStorage); err != nil {
		return nil, err
	}
	s := o.ExportStorage
	files, err := fiscalpg.NewArchiveFiles(storage.Service{Endpoint: s.Endpoint, Bucket: s.Bucket, Region: s.Region, Credentials: s.Credentials, Client: s.Client})
	if err != nil {
		return nil, err
	}
	return files, nil
}
