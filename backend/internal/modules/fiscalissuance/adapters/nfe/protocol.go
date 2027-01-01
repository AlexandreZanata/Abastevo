package nfe

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	protocolNumber = regexp.MustCompile(`^[0-9]{15}([0-9]{2})?$`)
	messageCode    = regexp.MustCompile(`^[0-9]{1,4}$`)
)

// Bounds of the optional alert group in TProtNFe of PL_010i v1.02.
const (
	maxMessages    = 5
	maxMessageText = 255
)

// authorized is the closed set of NT 2026.002 §2 (B-BR-FIS-102). 120 carries
// alerts and 150 was received late. Both authorize exactly like 100. A denial,
// a cancellation or any new code stays unresolved.
func authorized(status string) bool { return status == "100" || status == "120" || status == "150" }

// The small profile supports no asynchronous receipts, SOAP extensions, event
// history or mixed content. Names are checked by ancestry AND namespace.
type reply struct {
	top, protocol           map[string]string
	root, id                string
	topOrder, protocolOrder []string
	fragment                []byte
}

func parse(raw []byte, s Scope, namespace string) (Protocol, error) {
	root := "retConsStatServ"
	if s.AccessKey != "" {
		root = "retConsSitNFe"
	}
	v, ok := decode(raw, namespace, root)
	if !ok || !v.validHeader() {
		return Protocol{}, ErrUncertain
	}
	if s.AccessKey == "" {
		switch v.top["cStat"] {
		case "107":
			return Protocol{}, nil
		case "108", "109":
			return Protocol{}, ErrUnavailable
		}
		return Protocol{}, ErrUncertain
	}
	if v.top["chNFe"] != s.AccessKey {
		return Protocol{}, ErrUncertain
	}
	if v.top["cStat"] == "217" && v.protocol == nil {
		return Protocol{}, ErrNotFound
	}
	return v.match(raw, s)
}

func (v reply) validHeader() bool {
	_, ok := receiptInstant(v.top["dhRecbto"])
	return ok && v.top["tpAmb"] == "2" && v.top["cUF"] == "51" && v.top["verAplic"] != "" && v.top["xMotivo"] != ""
}

// TDateTimeUTC requires seconds and an explicit whole-hour offset.
func receiptInstant(value string) (time.Time, bool) {
	const layout = "2006-01-02T15:04:05-07:00"
	at, err := time.Parse(layout, value)
	_, offset := at.Zone()
	return at, err == nil && at.Year() >= 2000 && at.Year() < 2100 && offset >= -11*3600 && offset <= 12*3600 &&
		offset%3600 == 0 && at.Format(layout) == value
}

func (v reply) match(raw []byte, s Scope) (Protocol, error) {
	// A map preserves values but loses the XSD sequence. Use the same
	// narrow success profile on inquiry and archival paths. A 217 without
	// a protocol and service status responses never reach this predicate.
	header := []string{"tpAmb", "verAplic", "cStat", "xMotivo", "cUF", "dhRecbto"}
	if v.root == "retConsSitNFe" {
		header = append(header, "chNFe")
	}
	fixed := []string{"tpAmb", "verAplic", "chNFe", "dhRecbto", "nProt", "digVal", "cStat", "xMotivo"}
	if !slices.Equal(v.topOrder, append(header, "protNFe")) || len(v.protocolOrder) < len(fixed) ||
		!slices.Equal(v.protocolOrder[:len(fixed)], fixed) {
		return Protocol{}, ErrUncertain
	}
	messages, ok := v.messages(len(fixed))
	if !ok || !v.outcome() {
		return Protocol{}, ErrUncertain
	}
	p := v.protocol
	number := p["nProt"]
	when, ok := receiptInstant(p["dhRecbto"])
	processed, valid := receiptInstant(v.top["dhRecbto"])
	if !ok || !valid || when.After(processed) || p["tpAmb"] != "2" || p["verAplic"] == "" || p["xMotivo"] == "" ||
		p["chNFe"] != s.AccessKey || p["digVal"] != s.Digest || !protocolNumber.MatchString(number) || v.id != "" && v.id != "ID"+number {
		return Protocol{}, ErrUncertain
	}
	return Protocol{Number: number, ReceivedAt: when, Status: p["cStat"], Messages: messages, XML: raw}, nil
}

// outcome joins the two levels. A synchronous batch is processed (104). A
// lookup reports the document as found (100) or repeats its own exact code.
// The public tables do not settle which one MT sends for 120 and 150.
func (v reply) outcome() bool {
	outer, inner := v.top["cStat"], v.protocol["cStat"]
	if v.root == "retEnviNFe" {
		return outer == "104" && authorized(inner)
	}
	return authorized(inner) && (outer == "100" || outer == inner)
}

// messages reads zero to five complete pairs after the fixed fields.
func (v reply) messages(from int) ([]Message, bool) {
	rest := v.protocolOrder[from:]
	if len(rest)%2 != 0 || len(rest) > 2*maxMessages {
		return nil, false
	}
	var out []Message
	for i := 0; i < len(rest); i += 2 {
		if rest[i] != "cMsg" || rest[i+1] != "xMsg" {
			return nil, false
		}
		m := Message{Code: v.protocol[alertKey("cMsg", from+i)], Text: v.protocol[alertKey("xMsg", from+i+1)]}
		if !messageCode.MatchString(m.Code) || strings.TrimSpace(m.Text) != m.Text || utf8.RuneCountInString(m.Text) > maxMessageText {
			return nil, false
		}
		out = append(out, m)
	}
	return out, true
}

// alertKey separates the only repeatable names by position. An XML name can
// never contain the separator.
func alertKey(name string, position int) string { return name + "#" + strconv.Itoa(position) }

func decode(raw []byte, namespace, root string) (reply, bool) {
	v := reply{root: root, top: map[string]string{}}
	d := xml.NewDecoder(bytes.NewReader(raw))
	depth, count := 0, 0
	var field string
	var target map[string]string
	wrappers := []xml.Name{{Space: soapNS, Local: "Envelope"}, {Space: soapNS, Local: "Body"}, {Space: namespace, Local: "nfeResultMsg"}, {Space: nfeNS, Local: root}}
	var seen [4]bool
	hasInfo := false
	var start int64
	for {
		before := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return reply{}, false
		}
		switch t := tok.(type) {
		case xml.ProcInst:
			if before != 0 || t.Target != "xml" {
				return reply{}, false
			}
		case xml.StartElement:
			count++
			if count > 64 || depth >= 7 || field != "" || len(t.Attr) > 16 {
				return reply{}, false
			}
			name := t.Name.Local
			if depth >= 4 && t.Name.Space != nfeNS {
				return reply{}, false
			}
			switch depth {
			case 4:
				v.topOrder = append(v.topOrder, name)
			case 6:
				v.protocolOrder = append(v.protocolOrder, name)
			}
			switch {
			case depth < 4:
				if seen[depth] || t.Name != wrappers[depth] {
					return reply{}, false
				}
				seen[depth] = true
			case depth == 4 && name == "protNFe":
				if (root != "retConsSitNFe" && root != "retEnviNFe") || v.protocol != nil {
					return reply{}, false
				}
				start = before
				v.protocol = make(map[string]string)
			case depth == 5:
				if name != "infProt" || hasInfo {
					return reply{}, false
				}
				hasInfo = true
			default:
				if !allowed(name, root, depth) {
					return reply{}, false
				}
				target = v.top
				if depth == 6 {
					target = v.protocol
					if name == "cMsg" || name == "xMsg" {
						name = alertKey(name, len(v.protocolOrder)-1)
					}
				}
				if _, exists := target[name]; exists {
					return reply{}, false
				}
				field = name
				target[name] = ""
			}
			version := depth == 3 || depth == 4 && name == "protNFe"
			attrs := make(map[xml.Name]bool)
			for _, a := range t.Attr {
				if attrs[a.Name] {
					return reply{}, false
				}
				attrs[a.Name] = true
				switch {
				case a.Name.Space == "xmlns" || a.Name == (xml.Name{Local: "xmlns"}):
				case version && a.Name == (xml.Name{Local: "versao"}) && a.Value == "4.00":
					version = false
				case depth == 5 && a.Name == (xml.Name{Local: "Id"}) && a.Value != "":
					v.id = a.Value
				default:
					return reply{}, false
				}
			}
			if version {
				return reply{}, false
			}
			depth++
		case xml.CharData:
			if field != "" {
				if len(target[field])+len(t) > 1024 {
					return reply{}, false
				}
				target[field] += string(t)
			} else if len(bytes.TrimSpace(t)) > 0 {
				return reply{}, false
			}
		case xml.EndElement:
			if field != "" && strings.TrimSpace(target[field]) == "" {
				return reply{}, false
			}
			if depth == 5 && t.Name.Local == "protNFe" {
				v.fragment = raw[start:d.InputOffset()]
			}
			field = ""
			depth--
		default:
			return reply{}, false
		}
	}
	return v, depth == 0 && seen[3] && (v.protocol == nil || hasInfo)
}

func allowed(name, root string, depth int) bool {
	switch name {
	case "tpAmb", "verAplic", "cStat", "xMotivo", "dhRecbto":
		return true
	case "chNFe":
		return root == "retConsSitNFe" || root == "retEnviNFe" && depth == 6
	case "cUF":
		return depth == 4
	case "tMed", "dhRetorno", "xObs":
		return root == "retConsStatServ"
	case "nProt", "digVal", "cMsg", "xMsg":
		return depth == 6
	default:
		return false
	}
}
