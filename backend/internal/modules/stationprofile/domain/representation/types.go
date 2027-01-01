// Package representation evaluates the organization-held extension to
// stationprofile. No handler, feature switch or production store binds it.
// A service must supply independently authenticated facts within a locked
// transaction. The public registry and the declared holder remain separate.
package representation

import (
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/authority"
)

var (
	ErrDenied    = errors.New("FORBIDDEN")
	ErrFresh     = errors.New("FRESH_AUTH_REQUIRED")
	ErrConflict  = errors.New("CONFLICT")
	ErrInvalid   = errors.New("VALIDATION_FAILED")
	ErrEvidence  = errors.New("EVIDENCE_REQUIRED")
	ErrDuplicate = errors.New("CLAIM_DUPLICATE_OPEN")
	ErrLimit     = errors.New("CLAIM_LIMIT_REACHED")
	ErrSelf      = errors.New("SELF_REVIEW")
	ErrLast      = errors.New("LAST_STATION_ADMIN")
	ErrReused    = errors.New("OPERATION_ID_REUSED")
	ErrMissing   = errors.New("NOT_FOUND")
)

const (
	Admin     = "STATION_ADMIN"
	Manager   = "STATION_MANAGER"
	Attendant = "STATION_ATTENDANT"
	Same      = "SAME_ESTABLISHMENT"
	Branch    = "SAME_LEGAL_ENTITY"
	Mandate   = "MANDATE"
	Initial   = "INITIAL"
	Transfer  = "TRANSFER"
	Renewal   = "REVALIDATION"
	Recovery  = "RECOVERY"
)

// Principal comes from the authenticated caller, never the command. A
// scheduler has no user or staff identity and may never grant authority.
type Principal struct {
	Account, Membership string
	Fresh, Scheduler    bool
}

type Station struct {
	Operator, Revision, Survivor string
	Open                         bool
	ClosedAt                     time.Time
}
type Organization struct {
	Status    string
	OpenLimit int
}
type Entity struct {
	Organization, Establishment, Revision string
	Verified                              bool
	UnverifiedAt                          time.Time
}
type Member struct {
	Account, Organization, Revision, IdentityRef string
	Active, CanSubmit                            bool
}

// Evidence contains trusted verification outcomes and opaque identity
// references. The byte store, signer details and certificate material stay
// outside both the state and all messages or audit entries.
type Evidence struct {
	Declaration, Station, Member, Digest, PowersID, Revision                                     string
	Type                                                                                         string
	Bytes                                                                                        int
	Received                                                                                     time.Time
	SignatureValid, IndependentRegistry, Employee, MandateSigned, ScopesVerified, OperatorPowers bool
	MandateEnd                                                                                   time.Time
	Powers                                                                                       authority.CompanyFacts
}

type Recheck struct {
	Version                                           int
	Station, OperatorRevision, Entity, EntityRevision string
	Checked                                           time.Time
	Independent                                       bool
}

// Facts are resolved by trusted ports. No organization, catalog or evidence
// source is written by the representation workflow.
type Facts struct {
	Rechecks      map[string]Recheck
	Stations      map[string]Station
	Organizations map[string]Organization
	Entities      map[string]Entity
	Members       map[string]Member
	Accounts      map[string]bool
	Reviewers     map[string]bool
	Evidence      map[string]Evidence
}

type Claim struct {
	Employee                                                               bool
	ID, Station, Revision, Operator, Organization, Entity, Member, Account string
	Kind, Relation, Batch, Linked, Authority, State                        string
	Declaration, Proof, PowersID, ProofDigest, ProofType, Establishment    string
	Deadline, Progress, DeclaresUntil                                      time.Time
	Attempts                                                               int
	Reason, Message, Decider                                               string
	Decided                                                                time.Time
	ConsentAuthority                                                       string
	ConsentRevision                                                        int
	UpheldCase                                                             string
}
type Authority struct {
	ID, Station, Revision, Operator, Organization, Account, Entity, Claim, State string
	Decider, Reason                                                              string
	Decided, Until                                                               time.Time
	Version, TeamVersion                                                         int
	Reminders                                                                    int
	ReviewNeeded                                                                 bool
}
type Assignment struct {
	ID, Authority, Member, Role, Delegator string
	Until, Ended                           time.Time
}
type Contest struct {
	AuthorityVersion                                                                           int
	ID, Station, Claim, Authority, Opener, OriginalReviewer, State, Reviewer, Reason, FollowUp string
	Opened                                                                                     time.Time
}
type Event struct {
	Action, Actor, Target, Reason, Delegation string
	At                                        time.Time
}
type Notice struct {
	Audience, Target, Category string
	At                         time.Time
}
type Decision struct {
	Explanation                              string
	Target, Actor, Action, Reason, Reference string
	At                                       time.Time
}
type Receipt struct {
	Digest string
	Result Result
}
type Records struct {
	Claims      map[string]Claim
	Authorities map[string]Authority
	Team        map[string]Assignment
	Cases       map[string]Contest
	Operations  map[string]Receipt
	Decisions   []Decision
	Audit       []Event
	Notices     []Notice
}

func NewRecords() Records {
	return Records{Claims: map[string]Claim{}, Authorities: map[string]Authority{}, Team: map[string]Assignment{}, Cases: map[string]Contest{}, Operations: map[string]Receipt{}}
}

// Command contains references, never caller-supplied registry results,
// authorization decisions or raw evidence. Seen is the review snapshot.
type Command struct {
	Employee                                                       bool
	Version                                                        int
	Action, Operation, Station, Claim, Authority, Case, Assignment string
	Entity, Kind, Relation, Batch, Linked, Proof                   string
	Member, Role, Scope, Reason, Message, Seen                     string
	Months, Days, TeamVersion                                      int
	Until                                                          time.Time
	Temporary                                                      bool
}

// The response excludes other claimants, holder identifiers and evidence.
type Result struct {
	Required                                          EvidenceRequest
	ID, State, Declaration, Reason, Message, Snapshot string
	Deadline                                          time.Time
	Allowed, Replayed                                 bool
	Version                                           int
}
type Run struct {
	By    Principal
	Now   time.Time
	NewID func() string
	Facts Facts
}
