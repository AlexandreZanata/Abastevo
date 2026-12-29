package nfe

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"io"
)

type binding struct {
	endpoint, namespace, action string
	hash                        [32]byte
}

// These projections compare locally supplied SOAP 1.2 bindings to the fixed
// national operation profile. The separately approved digest covers the full
// reviewed WSDL, including the messages and all unprojected elements.
type definitions struct {
	XMLName   xml.Name `xml:"http://schemas.xmlsoap.org/wsdl/ definitions"`
	Namespace string   `xml:"targetNamespace,attr"`
	Binding   []struct {
		Operations []struct {
			Name string `xml:"name,attr"`
			SOAP []struct {
				Action string `xml:"soapAction,attr"`
			} `xml:"http://schemas.xmlsoap.org/wsdl/soap12/ operation"`
		} `xml:"http://schemas.xmlsoap.org/wsdl/ operation"`
	} `xml:"http://schemas.xmlsoap.org/wsdl/ binding"`
	Services []struct {
		Ports []struct {
			Addresses []struct {
				Location string `xml:"location,attr"`
			} `xml:"http://schemas.xmlsoap.org/wsdl/soap12/ address"`
		} `xml:"http://schemas.xmlsoap.org/wsdl/ port"`
	} `xml:"http://schemas.xmlsoap.org/wsdl/ service"`
}

func contract(model string, query bool, doc []byte) (binding, bool) {
	base := origin + "/nfews/v2/services/"
	if model == "65" {
		base = origin + "/nfcews/services/"
	}
	service, method, path := "NFeStatusServico4", "nfeStatusServicoNF", "NfeStatusServico4"
	if query {
		service, method, path = "NFeConsultaProtocolo4", "nfeConsultaNF", "NfeConsulta4"
	}
	ns := nfeNS + "/wsdl/" + service
	return checkBinding(doc, base+path, ns, method)
}

func checkBinding(doc []byte, endpoint, ns, method string) (binding, bool) {
	if len(doc) == 0 || len(doc) > 256<<10 {
		return binding{}, false
	}
	result := binding{endpoint: endpoint, namespace: ns, action: ns + "/" + method, hash: sha256.Sum256(doc)}
	var w definitions
	d := xml.NewDecoder(bytes.NewReader(doc))
	if d.Decode(&w) != nil || w.Namespace != ns {
		return binding{}, false
	}
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		data, ok := t.(xml.CharData)
		if err != nil || !ok || len(bytes.TrimSpace(data)) != 0 {
			return binding{}, false
		}
	}
	actions, addresses := 0, 0
	for _, b := range w.Binding {
		for _, op := range b.Operations {
			if op.Name != method {
				continue
			}
			for _, soap := range op.SOAP {
				if soap.Action != result.action {
					return binding{}, false
				}
				actions++
			}
		}
	}
	for _, service := range w.Services {
		for _, port := range service.Ports {
			for _, address := range port.Addresses {
				if address.Location != result.endpoint {
					return binding{}, false
				}
				addresses++
			}
		}
	}
	if actions != 1 || addresses != 1 {
		return binding{}, false
	}
	return result, true
}
