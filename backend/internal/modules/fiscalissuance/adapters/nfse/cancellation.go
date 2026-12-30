package nfse

import (
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
)

// PrepareCancellation renders the unsigned request of event 101101 in layout
// 1.02 (B-BR-FIS-223). It is review material: no term, earlier event or
// municipal rule was checked, and nothing here signs or sends it.
func PrepareCancellation(c dps.Cancellation) ([]byte, error) {
	if !c.Valid() {
		return nil, ErrInvalid
	}
	return []byte(`<pedRegEvento xmlns="` + namespace + `" versao="1.02"><infPedReg Id="PRE` + c.AccessKey + `101101"><tpAmb>2</tpAmb>` +
		`<verAplic>AbastevoBeta1</verAplic><dhEvento>` + c.At.Format(time.RFC3339) + `</dhEvento><CNPJAutor>` + c.ProviderCNPJ + `</CNPJAutor><chNFSe>` + c.AccessKey +
		`</chNFSe><e101101><xDesc>Cancelamento de NFS-e</xDesc><cMotivo>` + string(c.Reason) + `</cMotivo><xMotivo>` + escapeText.Replace(c.Text) +
		`</xMotivo></e101101></infPedReg></pedRegEvento>`), nil
}
