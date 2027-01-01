package nfse

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const (
	namespace   = "http://www.sped.fazenda.gov.br/nfse"
	signatureNS = "http://www.w3.org/2000/09/xmldsig#"
	invoice     = "/NFSe/infNFSe"
	info        = "/DPS/infDPS"
)

var (
	// Version 1.02, restricted to the provider-CNPJ profile.
	idPattern     = regexp.MustCompile(`^DPS[0-9]{7}2[0-9A-Z]{14}[0-9]{20}$`)
	keyPattern    = regexp.MustCompile(`^[0-9]{7}22[0-9A-Z]{14}[0-9]{22}[0-9A-Z]{4}[0-9]$`)
	serialPattern = regexp.MustCompile(`^[0-9]{1,5}$`)
	numberPattern = regexp.MustCompile(`^[1-9][0-9]{0,14}$`)
)

type declaration struct {
	id      string
	content [sha256.Size]byte
}

// inspect checks the routing profile and binds each reply to the original
// signed DPS bytes, including the original proof.
// XSD and XMLDSig verification are separate mandatory checks.
func inspect(raw []byte, key string) (declaration, bool) {
	if len(raw) == 0 || len(raw) > maxXML {
		return declaration{}, false
	}
	root := "/DPS"
	if key != "" {
		root = "/NFSe"
	}
	p := projection{fields: make(map[string]string), ids: make(map[string]bool)}
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	path := ""
	seen := false
	for {
		before := decoder.InputOffset()
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return declaration{}, false
		}
		switch t := token.(type) {
		case xml.ProcInst:
			if before != 0 || t.Target != "xml" {
				return declaration{}, false
			}
		case xml.StartElement:
			if len(t.Name.Local) > 96 || len(t.Attr) > 32 || strings.Count(path, "/") >= 48 {
				return declaration{}, false
			}
			if path == "" {
				if seen || "/"+t.Name.Local != root {
					return declaration{}, false
				}
				seen = true
			}
			path += "/" + t.Name.Local
			if !p.start(path, t, before) {
				return declaration{}, false
			}
		case xml.EndElement:
			p.active = ""
			if strings.TrimPrefix(path, invoice) == "/DPS" {
				p.content = sha256.Sum256(raw[p.startOffset:decoder.InputOffset()])
			}
			path = path[:strings.LastIndexByte(path, '/')]
		case xml.CharData:
			if path == "" && len(bytes.TrimSpace(t)) != 0 {
				return declaration{}, false
			}
			field := strings.TrimPrefix(path, invoice)
			if field != "" && p.active == field {
				if strings.HasSuffix(field, "/SignatureValue") {
					if len(bytes.TrimSpace(t)) > 0 {
						p.fields[field] = "present"
					}
					continue
				}
				if len(p.fields[field])+len(t) > 64 {
					return declaration{}, false
				}
				p.fields[field] += string(t)
			}
		default:
			return declaration{}, false
		}
	}
	return p.check(key)
}

type projection struct {
	fields      map[string]string
	ids         map[string]bool
	active      string
	startOffset int64
	content     [sha256.Size]byte
}

func (p *projection) start(path string, t xml.StartElement, offset int64) bool {
	field := strings.TrimPrefix(path, invoice)
	expected := namespace
	if strings.Contains(path, "/Signature/") || strings.HasSuffix(path, "/Signature") {
		expected = signatureNS
	}
	if p.active != "" || t.Name.Space != expected {
		return false
	}
	// E1228 prohibits prefixed application data. A single default namespace
	// per element keeps routing and signature targets unambiguous.
	attributes := map[string]bool{}
	for _, a := range t.Attr {
		if a.Name.Space != "" || attributes[a.Name.Local] {
			return false
		}
		attributes[a.Name.Local] = true
		if strings.EqualFold(a.Name.Local, "Id") {
			if len(a.Value) > 128 || len(p.ids) >= 128 || p.ids[a.Value] {
				return false
			}
			p.ids[a.Value] = true
		}
	}
	attr := ""
	p.active = ""
	switch field {
	case "/NFSe":
		attr = "versao"
	case "/DPS":
		p.startOffset = offset
		attr = "versao"
	case "": // infNFSe
		attr = "Id"
	case info:
		attr = "Id"
	case "/NFSe/Signature/SignedInfo/Reference", "/DPS/Signature/SignedInfo/Reference":
		attr = "URI"
	case "/NFSe/Signature", "/DPS/Signature":
	case "/NFSe/Signature/SignatureValue", "/DPS/Signature/SignatureValue", info + "/tpAmb", info + "/tpEmit", info + "/finNFSe", info + "/cLocEmi", info + "/prest/CNPJ",
		info + "/serie", info + "/nDPS", "/emit/CNPJ", "/cStat", "/ambGer", "/tpEmis", "/nNFSe":
		p.active = field
	case info + "/subst":
		return false
	default:
		switch t.Name.Local {
		case "Signature", "Reference", "DPS", "NFSe", "infNFSe", "infDPS":
			return false
		}
		return true
	}
	if _, exists := p.fields[field]; exists {
		return false
	}
	value := ""
	if attr != "" {
		for _, a := range t.Attr {
			if a.Name.Local == attr {
				if value != "" || a.Value == "" {
					return false
				}
				value = a.Value
			}
		}
		if value == "" {
			return false
		}
	}
	p.fields[field] = value
	return true
}

func (p projection) check(key string) (declaration, bool) {
	f := p.fields
	id := f[info]
	number, series := f[info+"/nDPS"], f[info+"/serie"]
	issuer, city := f[info+"/prest/CNPJ"], f[info+"/cLocEmi"]
	if f["/DPS"] != "1.02" || f[info+"/tpAmb"] != "2" || f[info+"/tpEmit"] != "1" || f[info+"/finNFSe"] != "0" ||
		!idPattern.MatchString(id) || !numberPattern.MatchString(number) || !serialPattern.MatchString(series) ||
		len(issuer) != 14 || len(city) != 7 || f["/DPS/Signature/SignatureValue"] == "" || f["/DPS/Signature/SignedInfo/Reference"] != "#"+id {
		return declaration{}, false
	}
	padded := fmt.Sprintf("%05s", series)
	if padded == "00000" || padded > "49999" || id != "DPS"+city+"2"+issuer+padded+fmt.Sprintf("%015s", number) {
		return declaration{}, false
	}
	if key != "" {
		if f["/NFSe"] != "1.02" || f["/NFSe/Signature/SignatureValue"] == "" || f[""] != "NFS"+key || f["/NFSe/Signature/SignedInfo/Reference"] != "#NFS"+key ||
			f["/cStat"] != "100" || f["/ambGer"] != "2" || f["/tpEmis"] != "1" || f["/emit/CNPJ"] != issuer ||
			!keyPattern.MatchString(key) || key[:23] != city+"22"+issuer || key[40:45] != padded ||
			!numberPattern.MatchString(f["/nNFSe"]) || key[23:36] != fmt.Sprintf("%013s", f["/nNFSe"]) {
			return declaration{}, false
		}
	}
	return declaration{id: id, content: p.content}, true
}
