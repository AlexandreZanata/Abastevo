// Package rehearsal supplies synthetic counterparts for the operator process
// (B-BR-FIS-240): an authority on the loopback interface, its client and a
// credential that no real certification authority can have issued. Nothing
// here has fiscal value. The serving application must never import it.
package rehearsal

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// Marker names the synthetic authority in every reply. A reply without it is
// refused, so an answer of a real authority can never enter this journal.
const Marker = "ABASTEVO-SINTETICO"

const (
	nfeNS   = "http://www.portalfiscal.inf.br/nfe"
	nfseNS  = "http://www.sped.fazenda.gov.br/nfse"
	maxBody = 1 << 20
	maxDocs = 10_000
)

// Outcome selects what the authority does with a new document.
type Outcome string

const (
	// Authorize stores the document and answers.
	Authorize Outcome = "authorized"
	// Refuse answers with a definitive refusal and stores nothing.
	Refuse Outcome = "rejected"
	// Late stores the document but the answer is lost. A lookup finds it.
	Late Outcome = "late"
	// Lost stores nothing and answers nothing. Lookups end in review.
	Lost Outcome = "lost"
)

func (o Outcome) valid() bool { return o == Authorize || o == Refuse || o == Late || o == Lost }

var (
	nfeKey    = regexp.MustCompile(`<infNFe versao="4\.00" Id="NFe([0-9A-Z]{44})">`)
	nfeDigest = regexp.MustCompile(`<DigestValue>([A-Za-z0-9+/]{27}=)</DigestValue>`)
	dpsID     = regexp.MustCompile(`<infDPS Id="(DPS[0-9]{8}[0-9A-Z]{14}[0-9]{20})"`)
	onlyNFe   = regexp.MustCompile(`^[0-9A-Z]{44}$`)
	onlyDPS   = regexp.MustCompile(`^DPS[0-9]{8}[0-9A-Z]{14}[0-9]{20}$`)
)

type stored struct {
	digest, number, at string
	invoice            []byte
}

// Authority keeps its documents in memory. A restart forgets them, and the
// lookups of that time then end in review, like with a real loss.
type Authority struct {
	mu        sync.Mutex
	outcome   Outcome
	clock     func() time.Time
	docs      map[string]stored
	submitted map[string]int
	number    int
}

func NewAuthority(outcome Outcome, clock func() time.Time) (*Authority, error) {
	if !outcome.valid() || clock == nil {
		return nil, ErrRefused
	}
	return &Authority{outcome: outcome, clock: clock, docs: map[string]stored{}, submitted: map[string]int{}}, nil
}

// Submissions counts how often the authority received this exact identity.
func (a *Authority) Submissions(id string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.submitted[id]
}

func (a *Authority) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil || r.Method != http.MethodPost || r.URL.RawQuery != "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	status, body := http.StatusNotFound, []byte(nil)
	switch r.URL.Path {
	case nfeSubmit:
		status, body = a.nfe(string(raw))
	case nfeLookup:
		status, body = a.findNFe(string(raw))
	case dpsSubmit:
		status, body = a.dps(raw)
	case dpsLookup:
		status, body = a.findDPS(string(raw))
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (a *Authority) now() string {
	return a.clock().In(time.FixedZone("MT", -4*3600)).Format("2006-01-02T15:04:05-07:00")
}

// keep refuses a second submission, which would be a defect of the process.
func (a *Authority) keep(id string, d stored) bool {
	a.submitted[id]++
	if a.submitted[id] > 1 || len(a.submitted) > maxDocs {
		return false
	}
	if a.outcome == Authorize || a.outcome == Late {
		a.docs[id] = d
	}
	return true
}

func one(pattern *regexp.Regexp, body string) string {
	found := pattern.FindAllStringSubmatch(body, 2)
	if len(found) != 1 {
		return ""
	}
	return found[0][1]
}

func (a *Authority) nfe(body string) (int, []byte) {
	key, digest := one(nfeKey, body), one(nfeDigest, body)
	if key == "" || digest == "" {
		return http.StatusBadRequest, nil
	}
	a.number++
	d := stored{digest: digest, number: fmt.Sprintf("1512600%08d", a.number), at: a.now()}
	if !a.keep(key, d) {
		return http.StatusConflict, nil
	}
	switch a.outcome {
	case Authorize:
		return http.StatusOK, soap("NFeAutorizacao4", "retEnviNFe", "104", d.at, "", protocol(key, d))
	case Refuse:
		const code = "778"
		return http.StatusOK, soap("NFeAutorizacao4", "retEnviNFe", "104", d.at, "",
			`<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><verAplic>`+Marker+`</verAplic><chNFe>`+key+`</chNFe><dhRecbto>`+d.at+
				`</dhRecbto><digVal>`+digest+`</digVal><cStat>`+code+`</cStat><xMotivo>Recusa sintetica</xMotivo></infProt></protNFe>`)
	}
	return http.StatusGatewayTimeout, nil
}

func protocol(key string, d stored) string {
	return `<protNFe versao="4.00"><infProt Id="ID` + d.number + `"><tpAmb>2</tpAmb><verAplic>` + Marker + `</verAplic><chNFe>` + key +
		`</chNFe><dhRecbto>` + d.at + `</dhRecbto><nProt>` + d.number + `</nProt><digVal>` + d.digest +
		`</digVal><cStat>100</cStat><xMotivo>Autorizacao sintetica</xMotivo></infProt></protNFe>`
}

func soap(service, root, status, at, key, protocol string) []byte {
	return []byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><nfeResultMsg xmlns="` + nfeNS + `/wsdl/` + service +
		`"><` + root + ` xmlns="` + nfeNS + `" versao="4.00"><tpAmb>2</tpAmb><verAplic>` + Marker + `</verAplic><cStat>` + status +
		`</cStat><xMotivo>Resposta sintetica</xMotivo><cUF>51</cUF><dhRecbto>` + at + `</dhRecbto>` + key + protocol + `</` + root +
		`></nfeResultMsg></s:Body></s:Envelope>`)
}

func (a *Authority) findNFe(key string) (int, []byte) {
	if !onlyNFe.MatchString(key) {
		return http.StatusBadRequest, nil
	}
	status, answer := "217", ""
	if d, ok := a.docs[key]; ok {
		status, answer = "100", protocol(key, d)
	}
	return http.StatusOK, soap("NFeConsultaProtocolo4", "retConsSitNFe", status, a.now(), "<chNFe>"+key+"</chNFe>", answer)
}

func (a *Authority) dps(body []byte) (int, []byte) {
	id := one(dpsID, string(body))
	if id == "" {
		return http.StatusBadRequest, nil
	}
	a.number++
	// DPS + city(7) + kind(1) + issuer(14) + series(5) + number(15).
	city, issuer := id[3:10], id[11:25]
	key := fmt.Sprintf("%s22%s%013d2612%s", city, issuer, a.number, id[25:30]+"TES10")
	d := stored{invoice: []byte(`<NFSe xmlns="` + nfseNS + `" versao="1.02"><infNFSe Id="NFS` + key + `"><nNFSe>` + fmt.Sprint(a.number) +
		`</nNFSe><verAplic>` + Marker + `</verAplic><ambGer>2</ambGer><tpEmis>1</tpEmis><cStat>100</cStat><emit><CNPJ>` + issuer + `</CNPJ></emit>` + string(body) +
		`</infNFSe><Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignedInfo><Reference URI="#NFS` + key +
		`"/></SignedInfo><SignatureValue>AA==</SignatureValue></Signature></NFSe>`)}
	if !a.keep(id, d) {
		return http.StatusConflict, nil
	}
	switch a.outcome {
	case Authorize:
		return http.StatusOK, d.invoice
	case Refuse:
		return http.StatusUnprocessableEntity, fmt.Appendf(nil, `{"codes":["E0010"],"processed_at":"%s"}`, a.clock().UTC().Format(time.RFC3339))
	}
	return http.StatusGatewayTimeout, nil
}

func (a *Authority) findDPS(id string) (int, []byte) {
	if !onlyDPS.MatchString(id) {
		return http.StatusBadRequest, nil
	}
	if d, ok := a.docs[id]; ok {
		return http.StatusOK, d.invoice
	}
	return http.StatusNotFound, nil
}
