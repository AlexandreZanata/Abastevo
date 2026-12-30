package nfe

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

// RefusalPolicy is an optional part of BatchPolicy (B-BR-FIS-121). It must
// authenticate the reply to this exact submission and approve the code for
// the authorizer. A policy without it can never close an attempt as rejected.
type RefusalPolicy interface {
	VerifyRefusal(ctx context.Context, scope Scope, lot uint64, code string, soap []byte) error
}

// Refusal55 names the authority finding. The message text stays in the SOAP.
type Refusal55 struct {
	Code       string
	ReceivedAt time.Time
}

// definitive is closed. Each code is mandatory for the model in the MOC read
// on 2026-12-29 and judges only the submitted document. Rule B09-20 (228)
// names model 55 only (B-BR-FIS-213). Codes that reveal an earlier use of the
// number (204, 205, 206, 218, 539) must stay out.
func definitive(model, code string) bool {
	switch code {
	case "228":
		return model == "55"
	case "207", "209", "213", "297", "298", "502", "503", "564", "703", "778":
		return true
	}
	return false
}

// Refused proves that the authority discarded this document. It accepts only
// the synchronous reply to the submission, with a protocol for the same key
// and no protocol number.
func (b *Batch55) Refused(ctx context.Context, soap []byte) (Refusal55, error) {
	if len(soap) == 0 || len(soap) > maxReply {
		return Refusal55{}, ErrUncertain
	}
	s, err := b.approved(ctx)
	if err != nil {
		return Refusal55{}, err
	}
	policy, ok := b.policy.(RefusalPolicy)
	if !ok || !present(policy) {
		return Refusal55{}, ErrUncertain
	}
	items, ok := leaves(soap)
	if !ok {
		return Refusal55{}, ErrUncertain
	}
	root := replyPath(false)
	const protocol = "protNFe/infProt/"
	order := []string{"@versao", "tpAmb", "verAplic", "cStat", "xMotivo", "cUF", "dhRecbto", "protNFe/@versao",
		protocol + "tpAmb", protocol + "verAplic", protocol + "chNFe", protocol + "dhRecbto"}
	if len(items) > len(order) && items[len(order)].path == root+protocol+"digVal" {
		order = append(order, protocol+"digVal")
	}
	order = append(order, protocol+"cStat", protocol+"xMotivo")
	for n := 0; n < 5 && len(items) > len(order); n++ {
		order = append(order, protocol+"cMsg", protocol+"xMsg")
	}
	if len(items) != len(order) {
		return Refusal55{}, ErrUncertain
	}
	v := make(map[string]string, len(items))
	for i, item := range items {
		if item.path != root+order[i] || item.text == "" {
			return Refusal55{}, ErrUncertain
		}
		v[order[i]] = item.text
	}
	digest, signed := v[protocol+"digVal"]
	processed, ok := receiptInstant(v["dhRecbto"])
	at, valid := receiptInstant(v[protocol+"dhRecbto"])
	code := v[protocol+"cStat"]
	if !ok || !valid || at.After(processed) || v["@versao"] != "4.00" || v["protNFe/@versao"] != "4.00" ||
		v["tpAmb"] != "2" || v[protocol+"tpAmb"] != "2" || v["cUF"] != "51" || v["cStat"] != "104" ||
		v[protocol+"chNFe"] != s.AccessKey || signed && digest != s.Digest || !definitive(s.Model, code) {
		return Refusal55{}, ErrUncertain
	}
	if policy.VerifyRefusal(ctx, s, b.lot, code, bytes.Clone(soap)) != nil || ctx.Err() != nil {
		return Refusal55{}, ErrUncertain
	}
	return Refusal55{Code: code, ReceivedAt: at}, nil
}

// Reply55 is what a correlated reply claims. It proves no outcome.
type Reply55 struct {
	// Codes holds the service status, then the document status, if any.
	Codes      []string
	ReceivedAt time.Time
}

var statusCode = regexp.MustCompile(`^[0-9]{3,4}$`)

// Observe55 correlates one unsuccessful or unverified reply by environment,
// UF, operation and access key (B-BR-FIS-125). Only a submission may lack the
// key, because a batch refusal names no document.
func Observe55(soap []byte, key string, lookup bool) (Reply55, bool) {
	if len(soap) == 0 || len(soap) > maxReply || !keyPattern.MatchString(key) {
		return Reply55{}, false
	}
	items, ok := leaves(soap)
	if !ok {
		return Reply55{}, false
	}
	root, v := replyPath(lookup), make(map[string]string)
	protocol := false
	for _, item := range items {
		name, inside := strings.CutPrefix(item.path, root)
		if !inside {
			return Reply55{}, false
		}
		protocol = protocol || strings.HasPrefix(name, "protNFe/")
		switch name {
		case "@versao", "tpAmb", "cUF", "cStat", "dhRecbto", "chNFe", "protNFe/infProt/tpAmb", "protNFe/infProt/chNFe", "protNFe/infProt/cStat":
			if _, twice := v[name]; twice {
				return Reply55{}, false
			}
			v[name] = item.text
		}
	}
	at, ok := receiptInstant(v["dhRecbto"])
	if !ok || v["@versao"] != "4.00" || v["tpAmb"] != "2" || v["cUF"] != "51" || !statusCode.MatchString(v["cStat"]) || lookup && v["chNFe"] != key {
		return Reply55{}, false
	}
	r := Reply55{Codes: []string{v["cStat"]}, ReceivedAt: at}
	if protocol {
		code := v["protNFe/infProt/cStat"]
		if v["protNFe/infProt/chNFe"] != key || v["protNFe/infProt/tpAmb"] != "2" || !statusCode.MatchString(code) {
			return Reply55{}, false
		}
		r.Codes = append(r.Codes, code)
	}
	return r, true
}

// Inquire55 is Lookup55 for a journal that also keeps undecided replies.
// A nonempty reply with an error is unverified and can never prove a match.
func (c *Client) Inquire55(ctx context.Context, key, digest string) ([]byte, [32]byte, error) {
	return c.inquire(ctx, "55", key, digest)
}

// Inquire65 is the same read operation for a client of model 65.
func (c *Client) Inquire65(ctx context.Context, key, digest string) ([]byte, [32]byte, error) {
	return c.inquire(ctx, "65", key, digest)
}

func (c *Client) inquire(ctx context.Context, model, key, digest string) ([]byte, [32]byte, error) {
	if c == nil || c.scope.Model != model || !present(ctx) || ctx.Err() != nil {
		return nil, [32]byte{}, ErrInvalid
	}
	s, request, err := c.inquiry(key, digest)
	if err != nil {
		return nil, [32]byte{}, err
	}
	raw, err := c.exchange(ctx, c.query, s, request)
	if err != nil {
		return nil, [32]byte{}, err
	}
	if _, err = c.judge(ctx, c.query, s, raw); err != nil {
		if _, ok := Observe55(raw, key, true); !ok || ctx.Err() != nil {
			return nil, [32]byte{}, err
		}
	}
	return raw, c.scope.CertificateDigest, err
}

func replyPath(lookup bool) string {
	service, root := authorizationNS, "retEnviNFe"
	if lookup {
		service, root = nfeNS+"/wsdl/NFeConsultaProtocolo4", "retConsSitNFe"
	}
	return "{" + soapNS + "}Envelope/{" + soapNS + "}Body/{" + service + "}nfeResultMsg/" + root + "/"
}

type leaf struct{ path, text string }

// leaves flattens one document into ordered values and attributes. Names in
// the NF-e namespace appear bare, all others with their namespace. It refuses
// mixed content, comments, directives and more than one root.
func leaves(raw []byte) ([]leaf, bool) {
	type node struct {
		path   string
		text   []byte
		parent bool
	}
	var items []leaf
	var open []node
	d := xml.NewDecoder(bytes.NewReader(raw))
	roots, elements := 0, 0
	for {
		before := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF {
			return items, roots == 1 && len(open) == 0
		}
		if err != nil {
			return nil, false
		}
		switch t := tok.(type) {
		case xml.ProcInst:
			if before != 0 || t.Target != "xml" {
				return nil, false
			}
		case xml.StartElement:
			elements++
			path := name(t.Name)
			if len(open) == 0 {
				roots++
			} else {
				parent := &open[len(open)-1]
				parent.parent = true
				path = parent.path + "/" + path
			}
			if elements > 2048 || len(open) >= 16 || len(t.Attr) > 16 {
				return nil, false
			}
			seen := make([]xml.Name, 0, len(t.Attr))
			for _, a := range t.Attr {
				if slices.Contains(seen, a.Name) {
					return nil, false
				}
				seen = append(seen, a.Name)
				if a.Name.Space == "xmlns" || a.Name == (xml.Name{Local: "xmlns"}) {
					continue
				}
				attr := a.Name.Local
				if a.Name.Space != "" {
					attr = name(a.Name)
				}
				items = append(items, leaf{path + "/@" + attr, a.Value})
			}
			open = append(open, node{path: path})
		case xml.CharData:
			if len(open) == 0 {
				if len(bytes.TrimSpace(t)) > 0 {
					return nil, false
				}
				continue
			}
			open[len(open)-1].text = append(open[len(open)-1].text, t...)
		case xml.EndElement:
			last := open[len(open)-1]
			open = open[:len(open)-1]
			text := strings.TrimSpace(string(last.text))
			if last.parent && text != "" {
				return nil, false
			}
			if !last.parent {
				items = append(items, leaf{last.path, text})
			}
		default:
			return nil, false
		}
	}
}

func name(n xml.Name) string {
	if n.Space == nfeNS {
		return n.Local
	}
	return "{" + n.Space + "}" + n.Local
}
