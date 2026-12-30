package nfe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/strictxml"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
)

// EventGate is the only way to a dispatcher past EventProfile (B-BR-FIS-220).
// The zero value follows the official status and is therefore closed. A
// synthetic gate exists only in a build with a database test tag.
type EventGate struct{ synthetic bool }

func (g EventGate) Open() bool { return g.synthetic || EventProfile() != ProfileUnsupported }

// EventPolicy is the independent trust boundary of one event, as BatchPolicy
// is for an invoice (B-BR-FIS-219). VerifyEvent returns the digest of the
// signed infEvento. The other two authenticate the exact reply, its route and
// its transport identity. Correlation alone establishes no provenance.
type EventPolicy interface {
	VerifyEvent(ctx context.Context, e event.Event, lot uint64, signed []byte) (string, error)
	VerifyRegistration(ctx context.Context, s EventScope, lookup bool, soap []byte) error
	VerifyRefusal(ctx context.Context, s EventScope, status string, soap []byte) error
}

// EventPolicyPresent rejects a nil interface and one that holds a nil value.
func EventPolicyPresent(p EventPolicy) bool { return present(p) }

// EventScope names the attempt that a policy judges.
type EventScope struct {
	Event             event.Event `json:"-"`
	Lot               uint64      `json:"-"`
	Digest            string      `json:"-"`
	CertificateDigest [32]byte    `json:"-"` // Only a lookup has one.
}

func (EventScope) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private MT event scope]") }

// EventBatch is one admitted and signed event. It has no submission method.
type EventBatch struct {
	event           event.Event
	lot             uint64
	signed          []byte
	frozen, leafPin [32]byte
	policy          EventPolicy
}

func (EventBatch) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private MT event batch]") }

// NewEventBatch admits the frozen bytes of one signed event. leafPin is the
// SHA-256 of the DER leaf from the independent approval.
func NewEventBatch(ctx context.Context, gate EventGate, e event.Event, lot uint64, signed []byte, frozen, leafPin [32]byte, policy EventPolicy) (*EventBatch, error) {
	if !gate.Open() || !e.Valid() || lot == 0 || lot > maxLot || !EventPolicyPresent(policy) {
		return nil, ErrInvalid
	}
	b := &EventBatch{event: e, lot: lot, signed: bytes.Clone(signed), frozen: frozen, leafPin: leafPin, policy: policy}
	if _, err := b.approved(ctx); err != nil {
		return nil, ErrInvalid
	}
	return b, nil
}

func (b *EventBatch) approved(ctx context.Context) (EventScope, error) {
	if b == nil || !present(ctx) || ctx.Err() != nil || sha256.Sum256(b.signed) != b.frozen {
		return EventScope{}, ErrInvalid
	}
	leaf, err := pinnedLeaf55(b.signed, b.leafPin)
	if err != nil {
		return EventScope{}, ErrInvalid
	}
	ref, err := VerifyCompactEvent(b.event, b.signed, leaf)
	if err != nil {
		return EventScope{}, ErrInvalid
	}
	digest, err := b.policy.VerifyEvent(ctx, b.event, b.lot, bytes.Clone(b.signed))
	if err != nil || ctx.Err() != nil || digest != ref {
		return EventScope{}, ErrInvalid
	}
	return EventScope{Event: b.event, Lot: b.lot, Digest: ref}, nil
}

// VerifyCompactEvent applies the exact-bytes profile of VerifyCompact55 to
// one event. Trust, revocation and the mandate remain policy checks.
func VerifyCompactEvent(e event.Event, signed, leafDER []byte) (string, error) {
	unsigned, err := PrepareEvent(e)
	if err != nil {
		return "", ErrInvalid
	}
	const closing = "</evento>"
	body, ok := strings.CutSuffix(string(unsigned), closing)
	content, match := strings.CutPrefix(body, `<evento xmlns="`+nfeNS+`" versao="`+eventVersion+`"><infEvento Id="`+e.ID()+`">`)
	if !ok || !match {
		return "", ErrInvalid
	}
	target := `<infEvento xmlns="` + nfeNS + `" Id="` + e.ID() + `">` + canonicalQuotes(content)
	return verifyEnveloped(body, closing, e.ID(), target, signed, leafDER, e.At())
}

// Prepare returns the private envEvento bytes, never an instruction to send.
func (b *EventBatch) Prepare(ctx context.Context) ([]byte, error) {
	if _, err := b.approved(ctx); err != nil {
		return nil, err
	}
	return PrepareEventBatch(b.event, b.lot, b.signed)
}

// Match accepts only an ordinary registration of this event in the reply to
// its own submission.
func (b *EventBatch) Match(ctx context.Context, soap []byte) (EventReply, error) {
	s, r, err := b.answer(ctx, soap)
	if err != nil {
		return EventReply{}, err
	}
	if !r.Effective() || b.policy.VerifyRegistration(ctx, s, false, bytes.Clone(soap)) != nil || ctx.Err() != nil {
		return EventReply{}, ErrUncertain
	}
	return r, nil
}

// Refused accepts only a listed rejection of this event in the reply to its
// own submission. A lookup never refuses.
func (b *EventBatch) Refused(ctx context.Context, soap []byte) (EventReply, error) {
	s, r, err := b.answer(ctx, soap)
	if err != nil {
		return EventReply{}, err
	}
	if r.Outcome != EventRefused || b.policy.VerifyRefusal(ctx, s, r.Status, bytes.Clone(soap)) != nil || ctx.Err() != nil {
		return EventReply{}, ErrUncertain
	}
	return r, nil
}

func (b *EventBatch) answer(ctx context.Context, soap []byte) (EventScope, EventReply, error) {
	s, err := b.approved(ctx)
	if err != nil {
		return EventScope{}, EventReply{}, err
	}
	r, err := MatchEventReply(b.event, b.lot, soap)
	return s, r, err
}

// MatchLookup finds this exact event in the consultation of its document
// (B-BR-FIS-219). pin identifies the transport of the lookup.
func (b *EventBatch) MatchLookup(ctx context.Context, soap []byte, pin [32]byte) (EventReply, error) {
	if pin == [32]byte{} {
		return EventReply{}, ErrInvalid
	}
	s, err := b.approved(ctx)
	if err != nil {
		return EventReply{}, err
	}
	s.CertificateDigest = pin
	r, err := matchEventLookup(b.event, b.signed, soap)
	if err != nil || !r.Effective() || b.policy.VerifyRegistration(ctx, s, true, bytes.Clone(soap)) != nil || ctx.Err() != nil {
		return EventReply{}, ErrUncertain
	}
	return r, nil
}

// matchEventLookup reads the MOC groups ER01 to ER10 and ZR01 to ZR05. Our
// signed event must be there once, element by element, beside its own
// registration. Its absence or another event with the same type and
// sequence decides nothing.
func matchEventLookup(e event.Event, signed, soap []byte) (EventReply, error) {
	ours, err := strictxml.Parse(signed, maxEvent)
	if err != nil {
		return EventReply{}, ErrInvalid
	}
	root, ok := replyRoot(soap, nfeNS+"/wsdl/NFeConsultaProtocolo4", "retConsSitNFe", "4.00")
	if !ok {
		return EventReply{}, ErrUncertain
	}
	isEvent := func(n *strictxml.Node) bool { return n.Is(nfeNS, "procEventoNFe") }
	first := slices.IndexFunc(root.Children, isEvent)
	if first < 0 {
		return EventReply{}, ErrUncertain
	}
	head, records := *root, root.Children[first:]
	head.Children = root.Children[:first]
	f, ok := values(&head, "tpAmb verAplic cStat xMotivo cUF dhRecbto chNFe protNFe? retCancNFe?")
	if at, valid := receiptInstant(f["dhRecbto"]); !ok || !valid || at.Before(e.At().Add(-clockTolerance)) || f["tpAmb"] != "2" || f["cUF"] != "51" || f["chNFe"] != e.Key().Text {
		return EventReply{}, ErrUncertain
	}
	var found EventReply
	for _, record := range records {
		if v, _ := record.Attr("versao"); !isEvent(record) || v != eventVersion || len(record.Attrs) != 1 || len(record.Children) != 2 ||
			!record.Children[0].Is(nfeNS, "evento") || !record.Children[1].Is(nfeNS, "retEvento") {
			return EventReply{}, ErrUncertain
		}
		if !sameEvent(record.Children[0], e) {
			continue
		}
		if !record.Children[0].Compact() || !identical(record.Children[0], ours) || found.Outcome != "" {
			return EventReply{}, ErrUncertain
		}
		if found, err = eventResult(e, record.Children[1]); err != nil {
			return EventReply{}, err
		}
	}
	if found.Outcome == "" {
		return EventReply{}, ErrUncertain
	}
	return found, nil
}

// identical compares two elements. The envelope around a reply may declare
// prefixes, so its canonical form differs from the one that we signed.
func identical(a, b *strictxml.Node) bool {
	if !a.Is(b.Space, b.Name) || a.Text != b.Text || len(a.Attrs) != len(b.Attrs) || len(a.Children) != len(b.Children) {
		return false
	}
	for _, x := range a.Attrs {
		if v, ok := b.Attr(x.Name); !ok || v != x.Value {
			return false
		}
	}
	for i, c := range a.Children {
		if !identical(c, b.Children[i]) {
			return false
		}
	}
	return true
}

// sameEvent compares the natural key of MOC rejection 573. A record that does
// not state it counts as ours, so that it can only make the answer uncertain.
func sameEvent(n *strictxml.Node, e event.Event) bool {
	text := func(name string) string {
		if len(n.Children) == 0 {
			return ""
		}
		for _, c := range n.Children[0].Children {
			if c.Is(nfeNS, name) {
				return c.Text
			}
		}
		return ""
	}
	key, kind, sequence := text("chNFe"), text("tpEvento"), text("nSeqEvento")
	return key == "" || kind == "" || sequence == "" || key == e.Key().Text && kind == string(e.Kind()) && sequence == strconv.Itoa(e.Sequence())
}

// EventObservation holds the codes of a correlated reply that decided
// nothing or that is read back for a report.
type EventObservation struct {
	Codes []string  `json:"-"`
	At    time.Time `json:"-"`
}

// ObserveEvent correlates one reply by operation, environment, UF and lot or
// access key. It never decides an outcome.
func ObserveEvent(e event.Event, lot uint64, lookup bool, soap []byte) (EventObservation, bool) {
	if !e.Valid() || len(soap) == 0 || len(soap) > maxReply {
		return EventObservation{}, false
	}
	if lookup {
		r, ok := Observe55(soap, e.Key().Text, true)
		return EventObservation{Codes: r.Codes, At: r.ReceivedAt}, ok
	}
	root, ok := replyRoot(soap, eventService, "retEnvEvento", eventVersion)
	if !ok {
		return EventObservation{}, false
	}
	f, ok := values(root, "idLote? tpAmb verAplic cOrgao cStat xMotivo retEvento?")
	if !ok || f["idLote"] != "" && f["idLote"] != strconv.FormatUint(lot, 10) || f["tpAmb"] != "2" || f["cOrgao"] != "51" || !statusCode.MatchString(f["cStat"]) {
		return EventObservation{}, false
	}
	o := EventObservation{Codes: []string{f["cStat"]}}
	result := root.Children[len(root.Children)-1]
	if !result.Is(nfeNS, "retEvento") {
		return o, true
	}
	if len(result.Children) == 0 || !result.Children[0].Is(nfeNS, "infEvento") {
		return EventObservation{}, false
	}
	seen := map[string]string{}
	for _, c := range result.Children[0].Children {
		if _, twice := seen[c.Name]; twice || c.Space != nfeNS {
			return EventObservation{}, false
		}
		seen[c.Name] = c.Text
	}
	if seen["chNFe"] != "" && seen["chNFe"] != e.Key().Text || !statusCode.MatchString(seen["cStat"]) {
		return EventObservation{}, false
	}
	o.Codes = append(o.Codes, seen["cStat"])
	o.At, _ = receiptInstant(seen["dhRegEvento"])
	return o, true
}
