package nfe

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The reply is written here and judged by the batch, as the worker does it:
// first a refusal, then an observation, then nothing.
func TestLeanFis2InvoiceReply(t *testing.T) {
	type in struct {
		Model, Digest                                         string
		Lookup, Document, Key, Protocol, Restricted, Approved bool
		Lot, Code                                             int
	}
	batch55, policy55, digest55 := newSample55(t)
	batch65, policy65, digest65 := newSample65(t)
	leancontract.Replay(t, "fis2/invoice-reply", func(c in) string {
		batch, policy, digest := batch55, policy55, digest55
		if c.Model == "65" {
			batch, policy, digest = batch65, policy65.samplePolicy55, digest65
		}
		policy.denyReply = !c.Approved
		if c.Digest != "SAME" {
			digest = map[string]string{"ABSENT": "", "OTHER": dg}[c.Digest]
		}
		reply, sample, key := refusal55(digest, fmt.Sprintf("%03d", c.Code), ""), syntheticGoods("55").AccessKey(), policy.sale.AccessKey()
		if !c.Document {
			reply = reply[:strings.Index(reply, "<protNFe")] + "</retEnviNFe>"
		}
		if c.Protocol {
			// Its place is before the digest, as in the layout.
			reply = strings.Replace(reply, "<digVal>", "<nProt>"+protocol+"</nProt><digVal>", 1)
		}
		reply = strings.Replace(reply, "<cStat>104", fmt.Sprintf("<cStat>%d", c.Lot), 1)
		if !c.Restricted {
			reply = strings.ReplaceAll(reply, "<tpAmb>2", "<tpAmb>1")
		}
		soap := string(soap55(reply))
		if c.Lookup {
			soap = strings.NewReplacer("retEnviNFe", "retConsSitNFe", batchService, nfeNS+"/wsdl/NFeConsultaProtocolo4").Replace(soap)
			soap = strings.Replace(soap, receiptTime+"</dhRecbto>", receiptTime+"</dhRecbto><chNFe>"+sample+"</chNFe>", 1)
		}
		foreign := map[string]string{"55": eventKey(t, "55", "000000009", "1"), "65": eventKey(t, "65", "000000009", "1")}[c.Model]
		if !c.Key {
			soap = strings.ReplaceAll(soap, sample, foreign)
		} else {
			soap = strings.ReplaceAll(soap, sample, key)
		}
		if got, err := batch.Refused(context.Background(), []byte(soap)); err == nil {
			if got.Code != fmt.Sprintf("%03d", c.Code) {
				t.Error("another code was recorded", got.Code)
			}
			return "REJECTED"
		}
		if _, ok := Observe55([]byte(soap), key, c.Lookup); ok {
			return "KEPT"
		}
		return "DROPPED"
	})
}

func TestLeanFis2EventReply(t *testing.T) {
	type in struct {
		Kind                       event.Kind
		Model, Number              string
		Status                     int
		Lookup, Lot, Key, Approved bool
	}
	type out struct{ Meaning, Outcome string }
	type sample struct {
		event  event.Event
		batch  *EventBatch
		policy *sampleEventPolicy
		signed []byte
	}
	samples := map[string]sample{}
	for _, c := range eventCases[:4] {
		e := syntheticEvent(t, c.kind, c.model, c.sequence)
		b, p, signed := sampleEventBatch(t, e)
		samples[string(c.kind)+c.model] = sample{e, b, p, signed}
	}
	leancontract.Replay(t, "fis2/event-reply", func(c in) out {
		s := samples[string(c.Kind)+c.Model]
		s.policy.deny = !c.Approved
		key, foreign := s.event.Key().Text, eventKey(t, c.Model, "000000009", "1")
		info := eventInfo(s.event, fmt.Sprint(c.Status), map[string]string{"": "", "NEW": eventNumber, "INVOICE": s.event.Protocol()}[c.Number])
		soap := eventReply(info)
		if c.Lookup {
			soap = consultation(key, "101", record(s.signed, info))
		}
		if !c.Key {
			soap = strings.ReplaceAll(soap, "<chNFe>"+key, "<chNFe>"+foreign)
		}
		if !c.Lot {
			soap = strings.Replace(soap, "<idLote>42", "<idLote>43", 1)
		}
		var got out
		// Both routes carry the same registration, so read it once with its lot.
		if r, err := MatchEventReply(s.event, 42, []byte(eventReply(info))); err == nil && c.Key {
			got.Meaning = string(r.Outcome)
		}
		matched, rejected := false, false
		if c.Lookup {
			_, err := s.batch.MatchLookup(t.Context(), []byte(soap), [32]byte{1})
			matched = err == nil
		} else {
			_, err := s.batch.Match(t.Context(), []byte(soap))
			matched = err == nil
			_, err = s.batch.Refused(t.Context(), []byte(soap))
			rejected = err == nil
		}
		_, observed := ObserveEvent(s.event, 42, c.Lookup, []byte(soap))
		names := []string{"MATCHED", "REJECTED", "KEPT", "DROPPED"}
		got.Outcome = names[slices.Index([]bool{matched, rejected, observed, true}, true)]
		return got
	})
}
