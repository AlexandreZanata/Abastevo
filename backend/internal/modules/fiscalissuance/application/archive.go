package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/archive"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

// ErrDocumentDenied names the right of a document step that the member lacks.
var ErrDocumentDenied = errors.New("fiscal: document authority required")

// ErrHoldChanged refuses a hold prepared against another revision.
var ErrHoldChanged = fmt.Errorf("fiscal: hold changed: %w", ErrConflict)

// Steps of a fiscal document that a route or command checks (B-BR-FIS-250).
// Issue and cancel are in the permission catalog, granted to no role, and have
// no policy here: nothing in this API can ask for them.
const (
	ReadDocument    = "read"
	PrepareDocument = "prepare"
	HoldDocument    = "hold"
)

// DocumentPolicy returns the fixed policy of one step, or an invalid one. A
// hold belongs to who approves: both decide what happens to a document that
// somebody else prepared.
func DocumentPolicy(step string) access.Policy {
	switch step {
	case ReadDocument:
		return access.Policy{Permission: "fiscal.document.read", Capability: "organizations", Effect: access.Read}
	case PrepareDocument:
		return access.Policy{Permission: "fiscal.document.prepare", Capability: "organizations", Effect: access.OperationalWrite, Fresh: true}
	case HoldDocument:
		// It keeps evidence and never spends a plan, so it also works after one
		// ended and in a closed company (B-BR-FIS-255).
		return access.Policy{Permission: "fiscal.document.approve", Capability: "organizations", Effect: access.ReduceAccess, Fresh: true}
	}
	return access.Policy{}
}

// ArchivedDocument describes one stored XML without its content.
type ArchivedDocument struct {
	ID     string `json:"document_id"`
	Model  string `json:"model"`
	Series int    `json:"series"`
	Number int64  `json:"number"`
	// StartsOn is the day written on the receipt of the authority.
	StartsOn string `json:"starts_on"`
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
	// HoldRevision is what a hold command must name.
	HoldRevision   int           `json:"hold_revision"`
	RetentionState archive.State `json:"retention_state"`
	RetentionUntil string        `json:"retention_until,omitempty"`
}

// FileName is unique in one company and carries no name or tax number.
func (d ArchivedDocument) FileName() string {
	return fmt.Sprintf("%s-%03d-%09d-%s.xml", strings.ToLower(d.Model), d.Series, d.Number, d.ID)
}

type ArchiveQuery struct {
	Month string `json:"month"`
}

// ArchivePosition is the last document of the previous page.
type ArchivePosition struct{ StartsOn, ID string }

type ArchivePage struct {
	Month string `json:"month"`
	// TermMonths is the retention setting. Zero says that no term was approved.
	TermMonths int                `json:"retention_months"`
	Items      []ArchivedDocument `json:"items"`
	More       bool               `json:"more"`
	Cursor     string             `json:"next_cursor"`
	Next       ArchivePosition    `json:"-"`
}

// ArchivedFile is the exact stored XML. It is content, so it never prints.
type ArchivedFile struct {
	ID     string `json:"document_id"`
	Name   string `json:"file_name"`
	SHA256 string `json:"sha256"`
	XML    string `json:"xml"`
}

func (ArchivedFile) String() string         { return "[private fiscal document]" }
func (f ArchivedFile) GoString() string     { return f.String() }
func (f ArchivedFile) LogValue() slog.Value { return slog.StringValue(f.String()) }

type HoldInput struct {
	DocumentID string         `json:"document_id"`
	Action     archive.Action `json:"action"`
	Reason     archive.Reason `json:"reason"`
	Revision   *int           `json:"expected_hold_revision"`
}

func (in HoldInput) Valid() bool {
	return audit.ValidID(in.DocumentID) && in.Revision != nil && *in.Revision >= 0 && *in.Revision < 1<<30 &&
		(in.Action == archive.Place || in.Action == archive.Release) && in.Reason.Valid()
}

// Archive reads the stored documents of one company and holds them.
type Archive interface {
	ArchiveList(context.Context, Principal, ArchiveQuery, ArchivePosition) (ArchivePage, error)
	ArchiveOpen(context.Context, Principal, string) (ArchivedFile, error)
	ArchiveHold(context.Context, Principal, string, HoldInput) (bool, error)
}

// ArchiveFiles is the private storage of the archive. Put never replaces a
// file and verifies what is stored. Get verifies the digest before it answers.
type ArchiveFiles interface {
	Put(context.Context, kernel.OrgScope, ArchiveObject, []byte) error
	Get(context.Context, kernel.OrgScope, ArchiveObject) ([]byte, error)
}

// MaxArchivedBytes bounds one document, as the operator journal does.
const MaxArchivedBytes = 1 << 20

// ArchiveObject identifies one immutable file by its document and content.
type ArchiveObject struct {
	DocumentID, SHA256 string
	Bytes              int64
}

func ArchiveObjectFor(document string, raw []byte) (ArchiveObject, error) {
	sum := sha256.Sum256(raw)
	object := ArchiveObject{DocumentID: document, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(raw))}
	if !object.valid() {
		return ArchiveObject{}, ErrInvalid
	}
	return object, nil
}

func (o ArchiveObject) valid() bool {
	digest, err := hex.DecodeString(o.SHA256)
	return audit.ValidID(o.DocumentID) && err == nil && len(digest) == sha256.Size && strings.ToLower(o.SHA256) == o.SHA256 &&
		o.Bytes > 0 && o.Bytes <= MaxArchivedBytes
}

// Prefix keeps the files of a document under their company.
func (o ArchiveObject) Prefix(root string, scope kernel.OrgScope) (string, error) {
	if scope.Validate() != nil || !o.valid() {
		return "", ErrInvalid
	}
	return root + scope.OrgID().String() + "/" + o.DocumentID + "/", nil
}

func (o ArchiveObject) Check(raw []byte) error {
	sum := sha256.Sum256(raw)
	if int64(len(raw)) != o.Bytes || hex.EncodeToString(sum[:]) != o.SHA256 {
		return ErrUnavailable
	}
	return nil
}

// ArchiveMonth accepts one calendar month from 2000 to 2099.
func ArchiveMonth(raw string) (time.Time, bool) {
	t, err := time.Parse("2006-01", raw)
	return t, err == nil && t.Format("2006-01") == raw && t.Year() >= 2000 && t.Year() <= 2099
}
