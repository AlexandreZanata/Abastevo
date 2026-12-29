package nfe

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/strictxml"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
)

// ProfileStatus tells whether official schemas cover a message.
type ProfileStatus string

const ProfileUnsupported ProfileStatus = "UNSUPPORTED"

// EventProfile reports the state of every event and of number disposal
// (B-BR-FIS-167). The pinned 010i v1.02 package has none of their schemas.
// A dispatcher must refuse this status. Change it only with the proof.
func EventProfile() ProfileStatus { return ProfileUnsupported }

const (
	maxEvent     = 32 << 10
	eventVersion = "1.00"
	mocTime      = "2006-01-02T15:04:05-07:00"

	// Accepted unaccented literal of MOC field HP20a.
	letterCondition = "A Carta de Correcao e disciplinada pelo paragrafo 1o-A do art. 7o do Convenio S/N, de 15 de dezembro de 1970 e pode ser utilizada para regularizacao de erro ocorrido na emissao de documento fiscal, desde que o erro nao esteja relacionado com: I - as variaveis que determinam o valor do imposto tais como: base de calculo, aliquota, diferenca de preco, quantidade, valor da operacao ou da prestacao; II - a correcao de dados cadastrais que implique mudanca do remetente ou do destinatario; III - a data de emissao ou de saida."
)

// EventXML is the content of one restricted event document. A signed value
// has only the expected position of a signature, which is not verified here.
type EventXML struct {
	Kind                event.Kind `json:"-"`
	AccessKey, Protocol string     `json:"-"`
	Text, Substitute    string     `json:"-"`
	Sequence            int        `json:"-"`
	OccurredAt          time.Time  `json:"-"`
	Signed              bool       `json:"-"`
}

func (EventXML) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private MT event]") }

// DisposalXML is the content of one restricted number disposal request.
type DisposalXML struct {
	Issuer, Model, Reason     string `json:"-"`
	Year, Series, First, Last int    `json:"-"`
	Signed                    bool   `json:"-"`
}

func (DisposalXML) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private MT disposal]") }

// PrepareEvent renders the unsigned document of an admitted decision
// (B-BR-FIS-165). It is private review material, not an instruction to send.
func PrepareEvent(e event.Event) ([]byte, error) {
	if !e.Valid() {
		return nil, ErrInvalid
	}
	return eventXML(e).render()
}

func eventXML(e event.Event) EventXML {
	x := EventXML{Kind: e.Kind(), AccessKey: e.Key().Text, Protocol: e.Protocol(), Text: e.Text(), Substitute: e.Substitute(), Sequence: e.Sequence(), OccurredAt: e.At()}
	if x.Kind == event.Correct {
		x.Protocol = "" // The layout of a letter has no authorization protocol.
	}
	return x
}

// render checks every field again because ReadEvent also uses it.
func (x EventXML) render() ([]byte, error) {
	key, err := event.ParseKey(x.AccessKey)
	if err != nil || x.Sequence < 1 || !event.Local(x.OccurredAt) || x.OccurredAt.Year() < 2000 || x.OccurredAt.Year() > 2099 {
		return nil, ErrInvalid
	}
	var b goodsXML
	b.WriteString(`<evento xmlns="` + nfeNS + `" versao="` + eventVersion + `"><infEvento Id="` + event.EventID(x.Kind, key.Text, x.Sequence) + `"><cOrgao>51</cOrgao><tpAmb>2</tpAmb>`)
	b.field("CNPJ", key.Issuer)
	b.field("chNFe", key.Text)
	b.field("dhEvento", x.OccurredAt.Format(mocTime))
	b.field("tpEvento", string(x.Kind))
	b.field("nSeqEvento", strconv.Itoa(x.Sequence))
	b.WriteString("<verEvento>" + eventVersion + `</verEvento><detEvento versao="` + eventVersion + `">`)
	valid := false
	switch x.Kind {
	case event.Correct:
		valid = key.Model == "55" && x.Sequence <= 20 && x.Protocol == "" && x.Substitute == "" && event.Text(x.Text, 15, 1000)
		b.WriteString("<descEvento>Carta de Correcao</descEvento>")
		b.field("xCorrecao", x.Text)
		b.field("xCondUso", letterCondition)
	case event.Cancel, event.Replace:
		valid = x.Sequence == 1 && protocolNumber.MatchString(x.Protocol) && event.Text(x.Text, 15, 255)
		if x.Kind == event.Replace {
			other, err := event.ParseKey(x.Substitute)
			valid = valid && err == nil && key.Model == "65" && other.Model == "65" && other.Issuer == key.Issuer && other.Text != key.Text
			b.WriteString("<descEvento>Cancelamento por substituicao</descEvento><cOrgaoAutor>51</cOrgaoAutor><tpAutor>1</tpAutor><verAplic>AbastevoBeta1</verAplic>")
		} else {
			valid = valid && x.Substitute == ""
			b.WriteString("<descEvento>Cancelamento</descEvento>")
		}
		b.field("nProt", x.Protocol)
		b.field("xJust", x.Text)
		if x.Kind == event.Replace {
			b.field("chNFeRef", x.Substitute)
		}
	}
	b.WriteString("</detEvento></infEvento></evento>")
	if !valid {
		return nil, ErrInvalid
	}
	return b.Bytes(), nil
}

// ReadEvent accepts only bytes that this adapter would write, with or without
// a signature after the target. Verify the signature with the trust package.
func ReadEvent(raw []byte) (EventXML, error) {
	root, signed, ok := signedRoot(raw, "evento", "infEvento", eventVersion)
	if !ok {
		return EventXML{}, ErrInvalid
	}
	x := EventXML{Signed: signed}
	info, ok := ordered(root.Children[0], "cOrgao tpAmb CNPJ chNFe dhEvento tpEvento nSeqEvento verEvento detEvento")
	if !ok {
		return EventXML{}, ErrInvalid
	}
	x.Kind, x.AccessKey = event.Kind(info["tpEvento"].Text), info["chNFe"].Text
	detail := info["detEvento"]
	order, text := "descEvento nProt xJust", "xJust"
	switch x.Kind {
	case event.Correct:
		order, text = "descEvento xCorrecao xCondUso", "xCorrecao"
	case event.Replace:
		order = "descEvento cOrgaoAutor tpAutor verAplic nProt xJust chNFeRef"
	}
	fields, ok := ordered(detail, order)
	if !ok {
		return EventXML{}, ErrInvalid
	}
	x.Text = fields[text].Text
	if n := fields["nProt"]; n != nil {
		x.Protocol = n.Text
	}
	if n := fields["chNFeRef"]; n != nil {
		x.Substitute = n.Text
	}
	var err, timeErr error
	x.Sequence, err = strconv.Atoi(info["nSeqEvento"].Text)
	x.OccurredAt, timeErr = time.Parse(mocTime, info["dhEvento"].Text)
	if err != nil || timeErr != nil || !x.sameBytes(raw, root) {
		return EventXML{}, ErrInvalid
	}
	return x, nil
}

func (x EventXML) sameBytes(raw []byte, root *strictxml.Node) bool {
	want, err := x.render()
	return err == nil && bytes.Equal(want, unsignedPart(raw, root))
}

// CheckSignedEvent binds signed bytes to one admitted decision.
func CheckSignedEvent(e event.Event, signed []byte) error {
	want, err := PrepareEvent(e)
	if err != nil {
		return err
	}
	return checkSigned(signed, want, "evento", "infEvento", eventVersion)
}

// CheckSignedDisposal binds signed bytes to one admitted disposal.
func CheckSignedDisposal(d event.Disposal, signed []byte) error {
	want, err := PrepareDisposal(d)
	if err != nil {
		return err
	}
	return checkSigned(signed, want, "inutNFe", "infInut", "4.00")
}

func checkSigned(signed, want []byte, root, target, version string) error {
	node, present, ok := signedRoot(signed, root, target, version)
	if !ok || !present || !bytes.Equal(want, unsignedPart(signed, node)) {
		return ErrInvalid
	}
	return nil
}

// PrepareEventBatch wraps one signed event. The lot identifies the attempt.
func PrepareEventBatch(e event.Event, lot uint64, signed []byte) ([]byte, error) {
	if lot == 0 || lot > maxLot || CheckSignedEvent(e, signed) != nil {
		return nil, ErrInvalid
	}
	var b bytes.Buffer
	b.WriteString(`<envEvento xmlns="` + nfeNS + `" versao="` + eventVersion + `"><idLote>` + strconv.FormatUint(lot, 10) + "</idLote>")
	b.Write(signed)
	b.WriteString("</envEvento>")
	return b.Bytes(), nil
}

const maxLot = 999_999_999_999_999

// PrepareDisposal renders an admitted number disposal without a signature.
func PrepareDisposal(d event.Disposal) ([]byte, error) {
	if !d.Valid() {
		return nil, ErrInvalid
	}
	g := d.Gap()
	return DisposalXML{Issuer: g.Issuer, Model: g.Model, Reason: g.Reason, Year: d.Year(), Series: g.Series, First: g.First, Last: g.Last}.render()
}

func (x DisposalXML) render() ([]byte, error) {
	if !companyPattern.MatchString(x.Issuer) || (x.Model != "55" && x.Model != "65") || x.Year < 6 || x.Year > 99 || x.Series < 1 || x.Series > 889 ||
		x.First < 1 || x.Last < x.First || x.Last > 999_999_999 || x.Last-x.First >= 10_000 || !event.Text(x.Reason, 15, 255) {
		return nil, ErrInvalid
	}
	var b goodsXML
	b.WriteString(`<inutNFe xmlns="` + nfeNS + `" versao="4.00"><infInut Id="` + event.DisposalID(x.Year, x.Issuer, x.Model, x.Series, x.First, x.Last) + `"><tpAmb>2</tpAmb><xServ>INUTILIZAR</xServ><cUF>51</cUF>`)
	b.field("ano", fmt.Sprintf("%02d", x.Year))
	b.field("CNPJ", x.Issuer)
	b.field("mod", x.Model)
	b.field("serie", strconv.Itoa(x.Series))
	b.field("nNFIni", strconv.Itoa(x.First))
	b.field("nNFFin", strconv.Itoa(x.Last))
	b.field("xJust", x.Reason)
	b.WriteString("</infInut></inutNFe>")
	return b.Bytes(), nil
}

// ReadDisposal follows the same exact-bytes rule as ReadEvent.
func ReadDisposal(raw []byte) (DisposalXML, error) {
	root, signed, ok := signedRoot(raw, "inutNFe", "infInut", "4.00")
	if !ok {
		return DisposalXML{}, ErrInvalid
	}
	f, ok := ordered(root.Children[0], "tpAmb xServ cUF ano CNPJ mod serie nNFIni nNFFin xJust")
	if !ok {
		return DisposalXML{}, ErrInvalid
	}
	x := DisposalXML{Issuer: f["CNPJ"].Text, Model: f["mod"].Text, Reason: f["xJust"].Text, Signed: signed}
	for name, target := range map[string]*int{"ano": &x.Year, "serie": &x.Series, "nNFIni": &x.First, "nNFFin": &x.Last} {
		n, err := strconv.Atoi(f[name].Text)
		if err != nil {
			return DisposalXML{}, ErrInvalid
		}
		*target = n
	}
	want, err := x.render()
	if err != nil || !bytes.Equal(want, unsignedPart(raw, root)) {
		return DisposalXML{}, ErrInvalid
	}
	return x, nil
}

func signedRoot(raw []byte, name, target, version string) (root *strictxml.Node, signed, ok bool) {
	root, err := strictxml.Parse(raw, maxEvent)
	if err != nil || !root.Is(nfeNS, name) || root.Start != 0 || root.End != len(raw) {
		return nil, false, false
	}
	v, _ := root.Attr("versao")
	switch {
	case v != version || len(root.Children) == 0 || !root.Children[0].Is(nfeNS, target):
		return nil, false, false
	case len(root.Children) == 1:
		return root, false, true
	}
	return root, true, len(root.Children) == 2 && root.Children[1].Is(signatureNS55, "Signature")
}

func unsignedPart(raw []byte, root *strictxml.Node) []byte {
	if len(root.Children) == 1 {
		return raw
	}
	s := root.Children[1]
	return append(bytes.Clone(raw[:s.Start]), raw[s.End:]...)
}

// ordered matches the exact child sequence. A question mark marks an
// optional field. Each field appears at most once in the official namespace.
func ordered(n *strictxml.Node, order string) (map[string]*strictxml.Node, bool) {
	found, next := map[string]*strictxml.Node{}, 0
	for name := range strings.FieldsSeq(order) {
		name, optional := strings.CutSuffix(name, "?")
		if next < len(n.Children) && n.Children[next].Is(nfeNS, name) {
			found[name] = n.Children[next]
			next++
		} else if !optional {
			return nil, false
		}
	}
	return found, next == len(n.Children)
}
