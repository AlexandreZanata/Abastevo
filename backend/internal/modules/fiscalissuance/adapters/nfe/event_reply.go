package nfe

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/strictxml"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
)

const (
	eventService    = nfeNS + "/wsdl/NFeRecepcaoEvento4"
	disposalService = nfeNS + "/wsdl/NFeInutilizacao4"
)

// EventOutcome is the correlated meaning of one reply (B-BR-FIS-166).
type EventOutcome string

const (
	EventRegistered EventOutcome = "REGISTERED"
	EventLate       EventOutcome = "REGISTERED_LATE"
	EventUnlinked   EventOutcome = "UNLINKED"
	EventDuplicate  EventOutcome = "DUPLICATE"
	EventRefused    EventOutcome = "REFUSED"
)

// EventReply is correlated evidence. It does not authenticate the authority.
type EventReply struct {
	Outcome    EventOutcome `json:"-"`
	Status     string       `json:"-"`
	Protocol   string       `json:"-"`
	RecordedAt time.Time    `json:"-"`
}

func (EventReply) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private MT event reply]") }

// Effective is true only for an ordinary registration linked to the document.
func (r EventReply) Effective() bool { return r.Outcome == EventRegistered }

// Rejections named by the MOC pages reviewed on 2026-12-29. Another status is
// unresolved, because an unknown code cannot prove that nothing was stored.
var (
	eventRejections = strings.Fields("170 187 188 203 219 221 222 236 240 249 250 252 304 408 450 455 466 489 490 494 501 572 574 577 578 579 580 " +
		"594 614 615 616 617 619 690 784 811 826 910 911 912 913 914 915 916 917 918 919 920 921 939 940")
	disposalRejections = strings.Fields("201 203 224 240 241 250 252 266 453 454 502")
)

// MatchEventReply correlates one SOAP reply with one admitted event and lot.
// Every failure is ErrUncertain and never permits another submission.
func MatchEventReply(e event.Event, lot uint64, soap []byte) (EventReply, error) {
	if !e.Valid() || lot == 0 || lot > maxLot {
		return EventReply{}, ErrInvalid
	}
	root, ok := replyRoot(soap, eventService, "retEnvEvento", eventVersion)
	if !ok {
		return EventReply{}, ErrUncertain
	}
	outer, ok := values(root, "idLote tpAmb verAplic cOrgao cStat xMotivo retEvento")
	if !ok || outer["idLote"] != strconv.FormatUint(lot, 10) || outer["tpAmb"] != "2" || outer["cOrgao"] != "51" || outer["cStat"] != "128" {
		return EventReply{}, ErrUncertain
	}
	return eventResult(e, root.Children[6])
}

// eventResult correlates one retEvento, whichever service returned it.
func eventResult(e event.Event, result *strictxml.Node) (EventReply, error) {
	if v, _ := result.Attr("versao"); v != eventVersion || len(result.Attrs) != 1 || len(result.Children) != 1 || !result.Children[0].Is(nfeNS, "infEvento") {
		return EventReply{}, ErrUncertain
	}
	info := result.Children[0]
	optional := ""
	switch e.Kind() {
	case event.Replace:
		optional = "cOrgaoAutor? "
	case event.Cancel:
		optional = "CNPJDest? CPFDest? emailDest? "
	}
	f, ok := values(info, "tpAmb verAplic cOrgao cStat xMotivo chNFe tpEvento? xEvento? nSeqEvento? "+optional+"dhRegEvento nProt?")
	at, valid := receiptInstant(f["dhRegEvento"])
	if !ok || !valid || f["tpAmb"] != "2" || f["cOrgao"] != "51" || f["chNFe"] != e.Key().Text || f["CNPJDest"] != "" && f["CPFDest"] != "" ||
		f["cOrgaoAutor"] != "" && f["cOrgaoAutor"] != "51" || at.Before(e.At().Add(-clockTolerance)) || !identified(info, f["nProt"]) {
		return EventReply{}, ErrUncertain
	}
	typed, sequenced := f["tpEvento"] == string(e.Kind()), f["nSeqEvento"] == strconv.Itoa(e.Sequence())
	if f["tpEvento"] != "" && !typed || f["nSeqEvento"] != "" && !sequenced {
		return EventReply{}, ErrUncertain
	}
	r := EventReply{Status: f["cStat"], Protocol: f["nProt"], RecordedAt: at}
	registered := typed && sequenced && protocolNumber.MatchString(r.Protocol) && r.Protocol != e.Protocol()
	switch {
	case r.Status == "135" && registered:
		r.Outcome = EventRegistered
	case r.Status == "155" && registered && e.Kind() == event.Cancel && e.Key().Model == "55":
		r.Outcome = EventLate
	case r.Status == "136" && registered:
		r.Outcome = EventUnlinked
	case r.Status == "573" && r.Protocol == "":
		r.Outcome = EventDuplicate
	case slices.Contains(eventRejections, r.Status) && r.Protocol == "":
		r.Outcome = EventRefused
	default:
		return EventReply{}, ErrUncertain
	}
	return r, nil
}

// MatchDisposalReply correlates one reply with one admitted number range.
func MatchDisposalReply(d event.Disposal, soap []byte) (EventReply, error) {
	if !d.Valid() {
		return EventReply{}, ErrInvalid
	}
	root, ok := replyRoot(soap, disposalService, "retInutNFe", "4.00")
	if !ok || len(root.Children) != 1 || !root.Children[0].Is(nfeNS, "infInut") {
		return EventReply{}, ErrUncertain
	}
	info, g := root.Children[0], d.Gap()
	f, ok := values(info, "tpAmb verAplic cStat xMotivo cUF ano? CNPJ? mod? serie? nNFIni? nNFFin? dhRecbto nProt?")
	at, valid := receiptInstant(f["dhRecbto"])
	if !ok || !valid || f["tpAmb"] != "2" || f["cUF"] != "51" || at.Before(g.BrokenAt.Add(-clockTolerance)) || !identified(info, f["nProt"]) {
		return EventReply{}, ErrUncertain
	}
	echoed := 0
	for name, want := range map[string]string{"ano": fmt.Sprintf("%02d", d.Year()), "CNPJ": g.Issuer, "mod": g.Model,
		"serie": strconv.Itoa(g.Series), "nNFIni": strconv.Itoa(g.First), "nNFFin": strconv.Itoa(g.Last)} {
		switch f[name] {
		case want:
			echoed++
		case "":
		default:
			return EventReply{}, ErrUncertain
		}
	}
	r := EventReply{Status: f["cStat"], Protocol: f["nProt"], RecordedAt: at}
	switch {
	case r.Status == "102" && echoed == 6 && protocolNumber.MatchString(r.Protocol):
		r.Outcome = EventRegistered
	case slices.Contains([]string{"206", "256", "563"}, r.Status) && (r.Protocol == "" || protocolNumber.MatchString(r.Protocol)):
		// Rule 563 may return the protocol of the earlier request. It is a
		// lookup hint, not the result of this attempt.
		r.Outcome = EventDuplicate
	case slices.Contains(disposalRejections, r.Status) && r.Protocol == "":
		r.Outcome = EventRefused
	default:
		return EventReply{}, ErrUncertain
	}
	return r, nil
}

// identified accepts the optional Id only when it repeats the protocol.
func identified(n *strictxml.Node, protocol string) bool {
	id, present := n.Attr("Id")
	return !present && len(n.Attrs) == 0 || len(n.Attrs) == 1 && protocol != "" && id == "ID"+protocol
}

func replyRoot(soap []byte, service, name, version string) (*strictxml.Node, bool) {
	n, err := strictxml.Parse(soap, maxReply)
	if err != nil || !n.Is(soapNS, "Envelope") {
		return nil, false
	}
	for _, step := range [][2]string{{soapNS, "Body"}, {service, "nfeResultMsg"}, {nfeNS, name}} {
		if len(n.Attrs) != 0 || len(n.Children) != 1 || !n.Children[0].Is(step[0], step[1]) {
			return nil, false
		}
		n = n.Children[0]
	}
	v, _ := n.Attr("versao")
	return n, v == version && len(n.Attrs) == 1
}

// values reads leaf text in the exact order. A group returns no text. An
// authority signature is an extra child and therefore stays unresolved.
func values(n *strictxml.Node, order string) (map[string]string, bool) {
	nodes, ok := ordered(n, order)
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(nodes))
	for name, node := range nodes {
		if len(node.Children) > 0 {
			continue
		}
		if len(node.Attrs) != 0 || strings.TrimSpace(node.Text) == "" || len(node.Text) > 1024 {
			return nil, false
		}
		out[name] = node.Text
	}
	return out, true
}
