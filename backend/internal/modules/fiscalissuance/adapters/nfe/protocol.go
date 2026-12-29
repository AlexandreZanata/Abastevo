package nfe

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strings"
	"time"
)

var protocolNumber = regexp.MustCompile(`^[0-9]{15}([0-9]{2})?$`)

// The deliberately small profile supports no batch, SOAP extensions, event
// history or mixed content. Names are checked by ancestry AND namespace.
type reply struct {
	top, protocol map[string]string
	id            string
}

func parse(raw []byte, s Scope, namespace string) (Protocol, error) {
	root := "retConsStatServ"
	if s.AccessKey != "" {
		root = "retConsSitNFe"
	}
	v, ok := decode(raw, namespace, root)
	if !ok || v.top["tpAmb"] != "2" || v.top["cUF"] != "51" || v.top["verAplic"] == "" || v.top["xMotivo"] == "" {
		return Protocol{}, ErrUncertain
	}
	if _, err := time.Parse(time.RFC3339, v.top["dhRecbto"]); err != nil {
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
	p := v.protocol
	number := p["nProt"]
	when, err := time.Parse(time.RFC3339, p["dhRecbto"])
	if err != nil || v.top["cStat"] != "100" || p["cStat"] != "100" || p["tpAmb"] != "2" || p["verAplic"] == "" || p["xMotivo"] == "" ||
		p["chNFe"] != s.AccessKey || p["digVal"] != s.Digest || !protocolNumber.MatchString(number) || v.id != "" && v.id != "ID"+number {
		return Protocol{}, ErrUncertain
	}
	return Protocol{Number: number, ReceivedAt: when, XML: raw}, nil
}

func decode(raw []byte, namespace, root string) (reply, bool) {
	v := reply{top: map[string]string{}}
	d := xml.NewDecoder(bytes.NewReader(raw))
	depth, count := 0, 0
	var field string
	var target map[string]string
	wrappers := []xml.Name{{Space: soapNS, Local: "Envelope"}, {Space: soapNS, Local: "Body"}, {Space: namespace, Local: "nfeResultMsg"}, {Space: nfeNS, Local: root}}
	var seen [4]bool
	hasInfo := false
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
			switch {
			case depth < 4:
				if seen[depth] || t.Name != wrappers[depth] {
					return reply{}, false
				}
				seen[depth] = true
			case depth == 4 && name == "protNFe":
				if root != "retConsSitNFe" || v.protocol != nil {
					return reply{}, false
				}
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
		return root == "retConsSitNFe"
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
