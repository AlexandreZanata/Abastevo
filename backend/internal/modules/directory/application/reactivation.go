package application

import (
	"encoding/json"
	"errors"
	"time"
)

// What keeps a station from being put back in the lists (B-BR-D14). The texts are
// all that the operator sees.
var (
	ErrStationListed   = errors.New("directory: the station is active already")
	ErrStatusUnknown   = errors.New("directory: the station is neither suspended nor revoked")
	ErrUnclearStation  = errors.New("directory: this CNPJ does not name exactly one station")
	ErrRegistryRefuses = errors.New("directory: the registry does not authorise the station")
	ErrRegistryDiffers = errors.New("directory: the registry says something else")
	ErrReadOnlyCopy    = errors.New("directory: this server has a read-only copy of the database; run the command on the primary server")
	// The registry names a station by its CNPJ.
	ErrStationWithoutCNPJ = errors.New("directory: the station has no CNPJ now, so the registry could never take it off the lists again")
	// The connection ended during the commit: written or not, nobody knows here.
	ErrNotConfirmed = errors.New("directory: the database did not confirm the change")
)

const (
	statusActive    = "active"
	statusSuspended = "suspended"
	statusRevoked   = "revoked"

	// ReactivationAudit is the action of the audit record. The refresh of the
	// registry reads it, and the feed of changes too.
	ReactivationAudit = "admin.station.reactivate"
)

// RegistryWord is the newest thing that the registry said about the
// authorisation of a station; the zero value is a registry that said nothing.
type RegistryWord struct {
	Says      string    // authorized, suspended or revoked
	Source    string    // the registry source that says it
	Effective time.Time // zero without a date in the source
	ReadAt    time.Time // the end of the run that brought it
}

// Refuses reports whether the registry says that the station is not authorised.
func (w RegistryWord) Refuses() bool { return w.Says == statusSuspended || w.Says == statusRevoked }

// Reactivation is the state of a station that an operator wants back in the lists.
type Reactivation struct {
	StationID, Name, MunicipalityCode, State, Status string

	HasCNPJ  bool // the registry can name it
	Registry RegistryWord
	// LastAt and LastReason are of the last time that an operator put it back.
	LastAt     time.Time
	LastReason string
}

// Check refuses a station that is not delisted or that the registry can no longer
// name, and a registry that the operator did not read as it is: against is the
// word that the operator decides against, empty for none.
func (r Reactivation) Check(against string) error {
	switch {
	case r.Status == statusActive:
		return ErrStationListed
	case r.Status != statusSuspended && r.Status != statusRevoked:
		return ErrStatusUnknown
	case !r.HasCNPJ:
		return ErrStationWithoutCNPJ
	case against == "" && r.Registry.Refuses():
		return ErrRegistryRefuses
	case against != "" && (!r.Registry.Refuses() || against != r.Registry.Says):
		return ErrRegistryDiffers
	}
	return nil
}

// AuditRecord is what the audit trail keeps of the decision.
type AuditRecord struct {
	Action, TargetType, TargetID, Reason string
	Before, After                        []byte
}

type auditedWord struct {
	Says   string    `json:"says"`
	Source string    `json:"source"`
	ReadAt time.Time `json:"read_at"`
}

// Record is the audit record of putting the station back. registry_read_until
// says which runs of the registry the operator had read.
func (r Reactivation) Record(reason string) (AuditRecord, error) {
	before := struct {
		Status   string       `json:"status"`
		Registry *auditedWord `json:"registry,omitempty"`
	}{Status: r.Status}
	after := struct {
		Status string     `json:"status"`
		Until  *time.Time `json:"registry_read_until,omitempty"`
	}{Status: statusActive}
	if r.Registry.Says != "" {
		read := r.Registry.ReadAt.UTC()
		before.Registry = &auditedWord{Says: r.Registry.Says, Source: r.Registry.Source, ReadAt: read}
		after.Until = &read
	}
	record := AuditRecord{Action: ReactivationAudit, TargetType: "station", TargetID: r.StationID, Reason: reason}
	var err error
	if record.Before, err = json.Marshal(before); err != nil {
		return AuditRecord{}, err
	}
	record.After, err = json.Marshal(after)
	return record, err
}
