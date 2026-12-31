package portalgen

import "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"

// surveyFacts are the period and the date that a price page states, in its
// source line and in its structured data (B-BR-SEO-82). They are empty on a
// page without a price.
type surveyFacts struct {
	Start, End string
	// Updated is the day Abastevo published its import of the survey. It is not
	// the day ANP published the survey, and it is never the build day.
	Updated string
	// Mean is true when the page shows a sample mean.
	Mean bool
	// Series is true when the period spans several surveys.
	Series bool
}

// anpPricesURL is the page of the survey that the source lines link.
const anpPricesURL = "https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/serie-historica-de-precos-de-combustiveis"

func revisionSurvey(revision enterpriseexport.Revision, mean bool) surveyFacts {
	return surveyFacts{Start: revision.SurveyStart, End: revision.SurveyEnd, Updated: revisionDataDate(revision, ""), Mean: mean}
}

func (g *generator) currentSurvey(mean bool) surveyFacts {
	if g.latest == nil {
		return surveyFacts{}
	}
	return revisionSurvey(*g.latest, mean)
}

// rowsSurvey is the current survey on a page that shows rows.
func (g *generator) rowsSurvey(rows []summaryRow) surveyFacts {
	if len(rows) == 0 {
		return surveyFacts{}
	}
	mean := false
	for _, row := range rows {
		mean = mean || row.HasMean
	}
	return g.currentSurvey(mean)
}

// addSurvey states the same facts in a page node. A field without a value is
// left out.
func (g *generator) addSurvey(node ldNode, survey surveyFacts) {
	if survey.Start == "" || survey.End == "" {
		return
	}
	node["temporalCoverage"] = survey.Start + "/" + survey.End
	if survey.Updated != "" {
		node["dateModified"] = survey.Updated
	}
	node["isBasedOn"] = ldNode{
		"@type": "CreativeWork", "name": "Levantamento de Preços de Combustíveis", "url": anpPricesURL,
		"publisher": ldNode{"@type": "Organization", "name": "Agência Nacional do Petróleo, Gás Natural e Biocombustíveis (ANP)"},
	}
	node["publisher"] = g.publisherNode()
}

// publisherNode shares the identifier of the organization that the landing
// describes on its home page.
func (g *generator) publisherNode() ldNode {
	return ldNode{"@type": "Organization", "@id": g.siteURL + "/#organization", "name": "Abastevo", "url": g.siteURL + "/"}
}
