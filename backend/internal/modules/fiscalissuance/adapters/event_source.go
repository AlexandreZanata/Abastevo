package adapters

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

type privateEvent struct{}

func (privateEvent) String() string                 { return "[private fiscal event record]" }
func (v privateEvent) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, v.String()) }
func (v privateEvent) MarshalJSON() ([]byte, error) { return json.Marshal(v.String()) }
func (v privateEvent) LogValue() slog.Value         { return slog.StringValue(v.String()) }

// EventApproval names one independently reviewed event document. PreviewHash
// is the SHA-256 of the unsigned bytes that Preview returned.
type EventApproval struct {
	privateEvent
	OperationID, DocumentID, ReviewerID, PreviewHash, LeafHash string
	// Supersedes names the refused or abandoned attempt that this one follows.
	Supersedes string
	Expires    int64
}

func (a EventApproval) valid(actor string, now time.Time) bool {
	hash := func(h string) bool {
		raw, err := hex.DecodeString(h)
		return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == h
	}
	return a.identified() && audit.ValidID(a.ReviewerID) && a.ReviewerID != actor && hash(a.PreviewHash) && hash(a.LeafHash) &&
		!now.IsZero() && a.Expires > now.Unix()
}

func (a EventApproval) identified() bool {
	return audit.ValidID(a.OperationID) && audit.ValidID(a.DocumentID) && a.OperationID != a.DocumentID &&
		(a.Supersedes == "" || audit.ValidID(a.Supersedes) && a.Supersedes != a.OperationID && a.Supersedes != a.DocumentID)
}

// EventRequest is what the operator asks. At is a whole second in MT time.
type EventRequest struct {
	privateEvent
	Kind        event.Kind
	Sequence    int
	At          time.Time
	Reason      string
	Corrections []event.Correction
	Substitute  string // Access key of the substitute, 110112 only.
}

// EventFacts are the reviewed rule and the answers that the journal cannot
// give. An unknown answer refuses the event. Substitute describes an
// authorized contingency document, which the invoice journal cannot hold.
type EventFacts struct {
	privateEvent
	Rule                                        event.Rule
	Circulated, Receivable, Blocked, Unanswered event.Fact
	Substitute                                  *event.Original
}

// eventSource is the sealed decision (B-BR-FIS-216).
type eventSource struct {
	privateEvent
	Approval EventApproval
	Request  EventRequest
	Rule     event.Rule
	Original event.Original
	// Substitute is absent except for 110112.
	Substitute *event.Original
	Admitted   time.Time
	Lot        int64
	// Digest identifies the signed invoice in a consultation.
	Digest string
	XML    []byte
}

const eventRecord = 1

type storedOriginal struct {
	AccessKey, Protocol                                     string
	IssuedAt, AuthorizedAt                                  time.Time
	Authorized, Circulated, Receivable, Blocked, Unanswered event.Fact
	LastSequence                                            int
	Corrected                                               []string
	Substance                                               event.Substance
}

func storeOriginal(o event.Original) storedOriginal {
	return storedOriginal{o.AccessKey, o.Protocol, o.IssuedAt, o.AuthorizedAt, o.Authorized, o.Circulated, o.Receivable, o.Blocked, o.Unanswered, o.LastSequence, o.Corrected, o.Substance}
}

func (o storedOriginal) original() event.Original {
	return event.Original{AccessKey: o.AccessKey, Protocol: o.Protocol, IssuedAt: o.IssuedAt, AuthorizedAt: o.AuthorizedAt, Authorized: o.Authorized,
		Circulated: o.Circulated, Receivable: o.Receivable, Blocked: o.Blocked, Unanswered: o.Unanswered, LastSequence: o.LastSequence, Corrected: o.Corrected, Substance: o.Substance}
}

type storedApproval struct {
	OperationID, DocumentID, ReviewerID, PreviewHash, LeafHash, Supersedes string
	Expires                                                                int64
}

type storedRequest struct {
	Kind        event.Kind
	Sequence    int
	At          time.Time
	Reason      string
	Corrections []event.Correction
	Substitute  string
}

type storedEvent struct {
	Version    int
	Approval   storedApproval
	Request    storedRequest
	Rule       event.Rule
	Original   storedOriginal
	Substitute *storedOriginal
	Admitted   time.Time
	Lot        int64
	Digest     string
	XML        []byte
}

func storeApproval(a EventApproval) storedApproval {
	return storedApproval{a.OperationID, a.DocumentID, a.ReviewerID, a.PreviewHash, a.LeafHash, a.Supersedes, a.Expires}
}

func storeRequest(r EventRequest) storedRequest {
	return storedRequest{r.Kind, r.Sequence, r.At, r.Reason, r.Corrections, r.Substitute}
}

// privateBytes is the explicit version 1 projection. The ordinary encoders of
// these types redact the record.
func (s eventSource) privateBytes() ([]byte, error) {
	v := storedEvent{Version: eventRecord, Approval: storeApproval(s.Approval), Request: storeRequest(s.Request), Rule: s.Rule,
		Original: storeOriginal(s.Original), Admitted: s.Admitted, Lot: s.Lot, Digest: s.Digest, XML: s.XML}
	if s.Substitute != nil {
		v.Substitute = new(storeOriginal(*s.Substitute))
	}
	return json.Marshal(v)
}

func openEventSource(raw []byte) (eventSource, error) {
	var v storedEvent
	if json.Unmarshal(raw, &v) != nil || v.Version != eventRecord {
		return eventSource{}, app.ErrUnavailable
	}
	a, r := v.Approval, v.Request
	s := eventSource{Approval: EventApproval{OperationID: a.OperationID, DocumentID: a.DocumentID, ReviewerID: a.ReviewerID, PreviewHash: a.PreviewHash,
		LeafHash: a.LeafHash, Supersedes: a.Supersedes, Expires: a.Expires},
		Request: EventRequest{Kind: r.Kind, Sequence: r.Sequence, At: r.At, Reason: r.Reason, Corrections: r.Corrections, Substitute: r.Substitute},
		Rule:    v.Rule, Original: v.Original.original(), Admitted: v.Admitted, Lot: v.Lot, Digest: v.Digest, XML: v.XML}
	if v.Substitute != nil {
		s.Substitute = new(v.Substitute.original())
	}
	again, err := s.privateBytes()
	if err != nil || !bytes.Equal(raw, again) {
		return eventSource{}, app.ErrUnavailable
	}
	return s, nil
}

// admit repeats the decision at one instant and renders its only document.
func (s eventSource) admit(now time.Time) (event.Event, []byte, error) {
	r := event.Request{Kind: s.Request.Kind, Sequence: s.Request.Sequence, At: s.Request.At, Reason: s.Request.Reason, Corrections: s.Request.Corrections, Substitute: s.Substitute}
	if (s.Substitute != nil) != (s.Request.Substitute != "") || s.Substitute != nil && s.Substitute.AccessKey != s.Request.Substitute {
		return event.Event{}, nil, event.BadSubstitute
	}
	e, err := event.Admit(s.Original, r, s.Rule, now)
	if err != nil {
		return event.Event{}, nil, err
	}
	raw, err := nfe.PrepareEvent(e)
	return e, raw, err
}

// frozen reopens the sealed decision at its own instant.
func (s eventSource) frozen() (event.Event, error) {
	e, raw, err := s.admit(s.Admitted)
	if err != nil || !bytes.Equal(raw, s.XML) || nfeHash(raw) != s.Approval.PreviewHash {
		return event.Event{}, app.ErrUnavailable
	}
	return e, nil
}

// eventBinding covers the approval and the request. The lot, the facts and
// the instant are decided later inside the transaction and are only sealed.
func eventBinding(org, member, actor string, a EventApproval, r EventRequest) string {
	raw, err := json.Marshal(struct {
		Approval storedApproval
		Request  storedRequest
	}{storeApproval(a), storeRequest(r)})
	if err != nil {
		return ""
	}
	return nfeHash([]byte("event.v1:" + org + ":" + member + ":" + actor + ":" + nfeHash(raw)))
}

// substance states what a substitute must repeat. The rehearsal sells one
// Simples item without ICMS.
func substance(s goods.Snapshot) event.Substance {
	recipient := "NONE"
	if id := s.BuyerCNPJ + s.BuyerCPF; id != "" {
		recipient = id
	}
	return event.Substance{TotalCentavos: s.AmountCentavos, Recipient: recipient, Items: []event.Item{{SKU: s.SKU, GTIN: s.Profile.GTIN, Description: s.Profile.Description,
		NCM: s.Profile.NCM, CFOP: "5102", Unit: s.Unit, QuantityMilli: s.QuantityMilli, UnitPrice: s.UnitPrice(), AmountCentavos: s.AmountCentavos, InTotal: true}}}
}
