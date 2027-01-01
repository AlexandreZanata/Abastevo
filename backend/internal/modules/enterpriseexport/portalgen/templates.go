package portalgen

const templates = `
{{define "gasolineFrequency"}}{{$l := .Locale}}
<section class="card matched" aria-labelledby="gasoline-frequency">
  <h2 id="gasoline-frequency">{{msg $l "frequency.title"}}</h2>
  <div class="price">{{.Count}}</div>
  <p>{{msg $l "frequency.description"}}</p>
  <p class="muted">{{.Period}}</p>
  <details>
    <summary>{{msg $l "frequency.details"}}</summary>
    <ul class="station-list">{{range .Rows}}
      <li><strong>{{.Period}}</strong> · {{.Status}}<br>{{msg $l "frequency.station"}} {{.StationPrice}} · {{.Sample}}</li>
    {{end}}</ul>
    <p>{{msg $l "frequency.method"}}</p>
  </details>
  <p class="matched-source">{{msg $l "frequency.source"}}</p>
</section>
{{end}}

{{define "tabIcons"}}{{if .HasLanding}}
  {{if not .Landing}}<link rel="preload" as="font" type="font/woff2" href="/assets/fonts/manrope-latin-wght.a30ddcd3.woff2" crossorigin>
  <link rel="preload" as="font" type="font/woff2" href="/assets/fonts/source-sans-3-latin-wght.19143dca.woff2" crossorigin>
  <link rel="stylesheet" href="/assets/language-picker.0b779891.css">
  <script type="module" src="/assets/language-picker.0a6803bb.js"></script>
  <link rel="stylesheet" href="/assets/navigation.20813bbe.css">
  <script type="module" src="/assets/navigation.04319bdd.js"></script>{{end}}
  <link rel="icon" href="{{.Landing}}/favicon.ico?v=2">
  <link rel="icon" type="image/svg+xml" sizes="any" href="{{.Landing}}/assets/brand/favicon-dark.svg?v=2" media="(prefers-color-scheme: dark)">
  <link rel="icon" type="image/svg+xml" sizes="any" href="{{.Landing}}/assets/brand/favicon.svg?v=2" media="(prefers-color-scheme: light)">
{{end}}{{end}}

{{define "head"}}<!DOCTYPE html>
<html lang="pt-BR">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <meta name="robots" content="{{.Robots}}">
  <title>{{tabTitle .HeadTitle}}</title>
  {{template "tabIcons" .}}
  <meta name="description" content="{{.Description}}">
  {{if .FeedHref}}<link rel="alternate" type="application/atom+xml" title="Fórum abastevo" href="{{.FeedHref}}">
  {{end}}{{if .Canonical}}<link rel="canonical" href="{{.Canonical}}">
  <meta property="og:type" content="{{if .OGType}}{{.OGType}}{{else}}website{{end}}">
  <meta property="og:site_name" content="abastevo">
  <meta property="og:locale" content="pt_BR">
  {{template "alternates" (languageLinks .Route)}}
  <meta property="og:url" content="{{.Canonical}}">
  <meta property="og:title" content="{{.HeadTitle}}">
  <meta property="og:description" content="{{.Description}}">
  <meta property="og:image" content="{{.OGImage}}">
  <meta name="twitter:card" content="summary_large_image">
  <meta name="twitter:title" content="{{.HeadTitle}}">
  <meta name="twitter:description" content="{{.Description}}">
  <meta name="twitter:image" content="{{.OGImage}}">
  {{if .ArticlePublished}}<meta property="article:published_time" content="{{.ArticlePublished}}">
  <meta property="article:modified_time" content="{{.ArticleModified}}">
  {{end}}{{end}}{{if .JSONLD}}<script type="application/ld+json">{{.JSONLD}}</script>{{end}}  {{if .CSSURL}}<link rel="stylesheet" href="{{.CSSURL}}">{{end}}
</head>
<body{{with .Hub}} class="hub hub-{{.}}"{{end}}>
  <a class="skip" href="#conteudo">Pular para o conteúdo</a>
  <header class="topbar">
    <div class="wrap topbar-inner">
      <a class="brand" href="{{if .HasLanding}}{{.Landing}}/{{else if .OfficialOnly}}/fiscalizacao/{{else}}/consultar/{{end}}" aria-label="abastevo — início"><span class="brand-logo" aria-hidden="true"></span><span class="brand-wordmark">abastevo</span></a>
      <nav class="topnav" aria-label="Navegação principal">
        {{template "navLinks" .TopNav}}
      </nav>
      <div class="topbar-actions">
        <a class="topbar-link" href="https://github.com/AlexandreZanata/abastevo" target="_blank" rel="noopener" aria-label="Ver no GitHub — Código com atribuição visível"><svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .3a12 12 0 0 0-3.8 23.4c.6.1.8-.3.8-.6v-2c-3.3.7-4-1.6-4-1.6-.6-1.4-1.4-1.8-1.4-1.8-1.1-.7.1-.7.1-.7 1.2.1 1.8 1.2 1.8 1.2 1.1 1.8 2.8 1.3 3.5 1 .1-.8.4-1.3.8-1.6-2.7-.3-5.5-1.3-5.5-5.9 0-1.3.5-2.4 1.2-3.2-.1-.3-.5-1.5.1-3.2 0 0 1-.3 3.3 1.2a11.5 11.5 0 0 1 6 0c2.3-1.5 3.3-1.2 3.3-1.2.6 1.7.2 2.9.1 3.2.8.8 1.2 1.9 1.2 3.2 0 4.6-2.8 5.6-5.5 5.9.4.4.8 1.1.8 2.2v3.3c0 .3.2.7.8.6A12 12 0 0 0 12 .3"/></svg><span class="hide-sm">GitHub</span></a>
        {{template "languagePicker" (languagePicker .Route)}}
        {{if .OfficialOnly}}<a class="pill-light hide-sm" href="/fiscalizacao/">Fiscalização</a>{{else}}<a class="pill-light hide-sm" href="/consultar/">Consultar preços</a>{{end}}
        <details class="nav-toggle" name="landing-header">
          <summary class="nav-button" aria-label="Abrir menu de navegação"><span aria-hidden="true"></span></summary>
          <nav class="site-nav" aria-label="Menu">
            {{if .OfficialOnly}}<a href="/fiscalizacao/">Fiscalização</a>{{else}}<a href="/consultar/">Consultar preços</a>
            {{template "navLinks" slice .TopNav 0 1}}
            <a href="/fiscalizacao/">Fiscalização</a>{{if .HasForum}}
            <a href="/forum/">Fórum</a>{{end}}{{end}}
            <a href="/metodologia/">Metodologia</a>
            {{if .HasLanding}}{{template "navLinks" slice .TopNav 1}}{{end}}
          </nav>
        </details>
      </div>
    </div>
  </header>
  <nav class="portal-nav" aria-label="Navegação do portal">
    <div class="wrap portal-nav-inner">
      {{if .OfficialOnly}}
      <a href="/fiscalizacao/" {{if eq .ActiveNav "fiscalizacao"}}aria-current="page"{{end}}>Fiscalização</a>
      <a href="/metodologia/" {{if eq .ActiveNav "metodologia"}}aria-current="page"{{end}}>Metodologia</a>
      {{else}}
      <a href="/consultar/" {{if eq .ActiveNav "consultar"}}aria-current="page"{{end}}>Consultar</a>
      <a href="/precos/" {{if eq .ActiveNav "precos"}}aria-current="page"{{end}}>Preços</a>
      <a href="/fiscalizacao/" {{if eq .ActiveNav "fiscalizacao"}}aria-current="page"{{end}}>Fiscalização</a>
      <a href="/curiosidades/" {{if eq .ActiveNav "curiosidades"}}aria-current="page"{{end}}>Curiosidades</a>
      {{if .HasForum}}<a href="/forum/" {{if eq .ActiveNav "forum"}}aria-current="page"{{end}}>Fórum</a>{{end}}
      <a href="/metodologia/" {{if eq .ActiveNav "metodologia"}}aria-current="page"{{end}}>Metodologia</a>
      {{end}}
    </div>
  </nav>
{{end}}

{{define "navLinks"}}{{range .}}<a href="{{.Href}}"{{with .Current}} aria-current="{{.}}"{{end}}>{{.Label}}{{if .Note}} <small>({{.Note}})</small>{{end}}</a>{{end}}{{end}}

{{define "alternates"}}{{range .}}<link rel="alternate" hreflang="{{.Code}}" href="{{.URL}}">
  {{if .OG}}<meta property="og:locale:alternate" content="{{.OG}}">{{end}}
  {{end}}{{end}}

{{define "languagePicker"}}{{if .Options}}
<details class="language-picker" name="landing-header">
  <summary aria-label="{{.Label}}">
    <span class="language-picker-globe" aria-hidden="true"></span>
    <span class="language-picker-code" aria-hidden="true">{{.Code}}</span>
  </summary>
  <ul class="language-picker-options">
  {{range .Options}}<li>{{if eq .Path $.Route}}<span lang="{{.Code}}" aria-current="true">{{.Label}}</span>{{else}}<a href="{{.Path}}" lang="{{.Code}}" hreflang="{{.Code}}">{{.Label}}</a>{{end}}</li>{{end}}
  </ul>
</details>{{end}}{{end}}

{{define "foot"}}
  {{if publicSite}}
  <div class="wrap portal-provenance">
        <p>{{template "anpPriceSource"}}. Cálculo e exibição: Abastevo.</p>
        <p>Publicação Abastevo: {{if .PublishedAt}}{{.PublishedAt}}{{else}}não publicada{{end}} · Pesquisa: {{if .Period}}{{.Period}}{{else}}sem pesquisa publicada{{end}}</p>
        <p>Não afiliado à ANP. Código sob licença de atribuição visível Abastevo. Dados datados; não é preço ao vivo.</p>
        <p><a href="/dados/">Baixar dados públicos</a> · <a href="/curiosidades/">Perguntas aprovadas</a></p>
  </div>
  {{template "publicFooter" .}}
  {{else}}
  <footer class="footer">
    <div class="wrap">
      <div class="footer-top">
        <a class="brand" href="{{if .HasLanding}}{{.Landing}}/{{else if .OfficialOnly}}/fiscalizacao/{{else}}/consultar/{{end}}" aria-label="abastevo — início"><span class="brand-logo" aria-hidden="true"></span><span class="brand-wordmark">abastevo</span></a>
        <p class="footer-tagline">Projeto aberto e independente, sem afiliação à ANP ou a qualquer governo. Preços da comunidade e a referência semanal da ANP andam separados, sempre com fonte e data.</p>
      </div>
      <div class="footer-cols">
        <nav aria-label="Produto"><h2>Produto</h2>{{if .OfficialOnly}}<a href="/fiscalizacao/">Fiscalização</a>{{else}}<a href="/consultar/">Consultar dados</a><a href="/fiscalizacao/">Fiscalização</a>{{if .HasForum}}<a href="/forum/">Fórum</a>{{end}}{{end}}<a href="/metodologia/">Metodologia</a></nav>
        {{if .OfficialOnly}}{{else}}<nav aria-label="Dados"><h2>Dados</h2><a href="/precos/">Preços</a><a href="/dados/">Baixar dados públicos</a><a href="/curiosidades/">Perguntas aprovadas</a></nav>{{end}}
        {{if .HasLanding}}<nav aria-label="Aprender"><h2>Aprender</h2><a href="{{.Landing}}/como-usar/">Como usar</a><a href="{{.Landing}}/guias/">Guias</a><a href="{{.Landing}}/ferramentas/">Ferramentas</a><a href="{{.Landing}}/#aplicativo">Aplicativo</a></nav>{{end}}
        <nav aria-label="Projeto"><h2>Projeto</h2>{{if .HasLanding}}<a href="{{.Landing}}/sobre/">Sobre</a><a href="{{.Landing}}/politica-editorial/">Política editorial</a>{{end}}<a href="https://github.com/AlexandreZanata/abastevo">GitHub</a><a href="https://github.com/AlexandreZanata/abastevo/issues">Contato</a><a href="https://github.com/AlexandreZanata/abastevo/blob/main/TRADEMARKS.md">TRADEMARKS</a></nav>
        {{if .HasLanding}}<nav aria-label="Privacidade"><h2>Privacidade</h2><a href="{{.Landing}}/privacidade/">Privacidade</a><a href="{{.Landing}}/excluir-conta/">Excluir conta</a><a href="{{.Landing}}/termos/">Termos</a></nav>{{end}}
      </div>
      <div class="footer-legal">
        {{if .OfficialOnly}}
        <p>{{template "anpFinesSource"}}. Cálculo e exibição: Abastevo.</p>
        <p>Publicação Abastevo: {{if .PublishedAt}}{{.PublishedAt}}{{else}}não publicada{{end}} · Recorte oficial de fiscalização, event-level.</p>
        <p>Não afiliado à ANP. Código sob licença de atribuição visível Abastevo. Dados datados; multa não prova adulteração, culpa ou definitividade.</p>
        {{else}}
        <p>{{template "anpPriceSource"}}. Cálculo e exibição: Abastevo.</p>
        <p>Publicação Abastevo: {{if .PublishedAt}}{{.PublishedAt}}{{else}}não publicada{{end}} · Pesquisa: {{if .Period}}{{.Period}}{{else}}sem pesquisa publicada{{end}}</p>
        <p>Não afiliado à ANP. Código sob licença de atribuição visível Abastevo. Dados datados; não é preço ao vivo.</p>
        {{end}}
      </div>
    </div>
  </footer>
  {{end}}
  {{if .ScriptURL}}<script type="module" src="{{.ScriptURL}}" defer></script>{{end}}
</body>
</html>{{end}}

{{define "modules"}}{{with playInvite .}}
{{template "appInvite" .}}
{{end}}{{range .Modules}}{{if .Links}}<section class="link-module">
  <h2>{{.Title}}</h2>
  <ul class="link-list">{{range .Links}}<li><a href="{{.Href}}">{{.Label}}</a>{{if .Note}} <span class="muted">{{.Note}}</span>{{end}}</li>{{end}}</ul>
</section>{{end}}{{end}}{{end}}

{{define "crumbs"}}{{if gt (len .Breadcrumbs) 1}}{{template "crumbTrail" (crumbTrail "Caminho da página" .Breadcrumbs)}}{{end}}{{end}}

{{define "crumbTrail"}}<div class="wrap crumb-row"><nav class="site-crumb" aria-label="{{.Label}}">{{range $i, $c := .Items}}{{if $i}} / {{end}}{{if $c.Current}}<strong aria-current="page">{{$c.Label}}</strong>{{else}}<a href="{{$c.Href}}">{{$c.Label}}</a>{{end}}{{end}}</nav></div>{{end}}

{{define "summary"}}{{if .Rows}}<div class="table-wrap">
  <table>
    <caption>Resumo por combustível{{if .Period}}, pesquisa da ANP de {{.Period}}{{end}}; amostra, observações de origem e média da amostra (cálculo abastevo)</caption>
    <thead>
      <tr><th scope="col">Combustível</th><th scope="col">Unidade</th><th scope="col" class="num">Amostra</th><th scope="col" class="num">Observações</th><th scope="col" class="num">Mínimo</th><th scope="col" class="num">Máximo</th><th scope="col" class="num">Média da amostra</th><th scope="col" class="num">Dispersão</th><th scope="col">Amostra</th></tr>
    </thead>
    <tbody>
      {{range .Rows}}<tr>
        <td>{{if .FuelHref}}<a href="{{.FuelHref}}">{{.Fuel}}</a>{{else}}{{.Fuel}}{{end}}</td><td>{{unitShort .Unit}}</td>
        <td class="num">{{.Stations}} {{plural .Stations "posto" "postos"}}</td><td class="num">{{.Observations}}</td>
        <td class="num">{{brl .Min}}</td><td class="num">{{brl .Max}}</td><td class="num">{{if .HasMean}}{{brl .Mean}}{{else}}—{{end}}</td><td class="num">{{brl .Spread}}</td>
        <td>{{if .Insufficient}}<span class="tag tag-warn">amostra pequena</span>{{else}}—{{end}}</td>
      </tr>{{end}}
    </tbody>
  </table>
</div>{{else}}<div class="notice"><strong>Sem resumo nesta pesquisa.</strong><p>Não há observações compatíveis para este recorte.</p></div>{{end}}{{end}}

{{define "parityLine"}}{{with .}}<p>Etanol ÷ gasolina comum nesta amostra: {{.Ratio}} (referência geral: 70%). <a href="/precos/etanol-ou-gasolina/">Ver por estado e cidade</a></p>
  {{if .SampleFragment}}<p><a class="sample-link" href="{{print "/ferramentas/etanol-ou-gasolina/" .SampleFragment}}">{{.CalculatorLabel}}</a></p>{{end}}{{end}}{{end}}

{{define "parityTable"}}<div class="table-wrap"><table>
    <caption>Relação entre as médias da amostra de etanol hidratado e de gasolina comum; cálculo abastevo</caption>
    <thead><tr><th scope="col">Área</th><th scope="col" class="num">Etanol (média da amostra)</th><th scope="col" class="num">Gasolina comum (média da amostra)</th><th scope="col" class="num">Relação</th><th scope="col" class="num">Postos (etanol / gasolina)</th><th scope="col">Referência de 70%</th></tr></thead>
    <tbody>{{range .}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td class="num">{{brl .EthanolMean}}</td><td class="num">{{brl .GasolineMean}}</td><td class="num">{{.Ratio}}</td><td class="num">{{.EthanolStations}} / {{.GasolineStations}}</td><td>{{.Position}}</td></tr>{{end}}</tbody>
  </table></div>{{end}}

{{define "anpPriceSource"}}<strong>Fonte:</strong> <a href="https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/serie-historica-de-precos-de-combustiveis">ANP</a>, Levantamento de Preços de Combustíveis{{end}}
{{define "nameBreak"}}<span class="search-label"> · </span>{{end}}
{{define "citationAddress"}}{{if .Canonical}} Disponível em: <span class="source-url">{{.Canonical}}</span>.{{end}}{{end}}
{{define "priceSource"}}<div class="source">{{if .Survey.Start}}<p data-citation>{{template "anpPriceSource"}}, {{if .Survey.Series}}pesquisas semanais{{else}}pesquisa{{end}} de {{periodLabel .Survey.Start .Survey.End}}.{{if .Survey.Mean}} Média calculada pelo Abastevo.{{end}}{{template "citationAddress" .}}</p>{{template "updated" .}}{{if .HasLanding}}<p><a href="{{.Landing}}/pesquisa-com-ia/">Como usar e citar estes dados</a></p>{{end}}{{else}}<p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}.</p>{{end}}</div>{{end}}
{{define "updated"}}{{with .Survey.Updated}}<p>Dados atualizados no Abastevo em <time datetime="{{.}}">{{dateBR .}}</time>.</p>{{end}}{{end}}
{{define "anpFinesSource"}}<strong>Fonte:</strong> <a href="https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos">ANP</a>, multas aplicadas{{end}}

{{define "parity"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Etanol ou gasolina: relação de preços por estado e cidade</h1>
  <p class="lead">{{.Lead}}</p>
  <div class="notice"><strong>Como ler.</strong><p>A regra geral usa 70% como referência: abaixo disso, o etanol costuma render mais por real gasto; acima, a gasolina. O ponto de equilíbrio do seu carro pode ser diferente.{{if .CalculatorHref}} Faça a conta com os seus números <a href="{{.CalculatorHref}}">na calculadora de etanol ou gasolina</a>. <a href="{{.GuideHref}}">Entenda a regra dos 70%</a>.{{end}}</p></div>
  <h2>Brasil</h2>
  {{template "parityTable" .National}}
  {{if .States}}<h2>Por estado</h2>
  {{template "parityTable" .States}}{{end}}
  {{if .Cities}}<h2>Por cidade</h2>
  {{template "parityTable" .Cities}}{{end}}
  <p class="muted">Só há relação quando o etanol e a gasolina comum têm pelo menos 5 postos cada na amostra da área.</p>
  {{template "modules" .}}
  {{template "priceSource" .}}
  <div class="links"><a href="/precos/">Preços no Brasil</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "bulletinCities"}}<div class="table-wrap"><table>
    <caption>Gasolina comum, média da amostra por litro; só cidades com pelo menos 5 postos</caption>
    <thead><tr><th scope="col" class="num">Posição</th><th scope="col">Cidade</th><th scope="col" class="num">Média da amostra</th><th scope="col" class="num">Postos</th></tr></thead>
    <tbody>{{range .}}<tr><td class="num">{{.Position}}</td><td>{{if .Href}}<a href="{{.Href}}">{{.Label}}</a>{{else}}{{.Label}}{{end}}</td><td class="num">{{brl .Mean}}</td><td class="num">{{.Stations}}</td></tr>{{end}}</tbody>
  </table></div>{{end}}

{{define "bulletinCity"}}{{with .}}{{if .Href}}<a href="{{.Href}}">{{.Name}}</a>{{else}}{{.Name}}{{end}} — {{brl .Mean}}{{else}}—{{end}}{{end}}

{{define "bulletin"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{.Heading}}</h1>
  <p class="lead">{{.Lead}}</p>
  <h2>Brasil</h2>
  <p>Média da amostra da gasolina comum no Brasil: <strong>{{brl .NationalMean}}</strong> em {{.NationalStations}} postos.</p>
  {{if .Lowest}}<h3>Menores médias da amostra</h3>
  {{template "bulletinCities" .Lowest}}{{end}}
  {{if .Highest}}<h3>Maiores médias da amostra</h3>
  {{template "bulletinCities" .Highest}}{{end}}
  <h2>Por estado</h2>
  <div class="table-wrap"><table>
    <caption>Gasolina comum, média da amostra por litro. Menor e maior média só com pelo menos 2 cidades comparadas</caption>
    <thead><tr><th scope="col">Estado</th><th scope="col" class="num">Média do estado</th><th scope="col" class="num">Postos</th><th scope="col" class="num">Cidades comparadas</th><th scope="col">Menor média</th><th scope="col">Maior média</th></tr></thead>
    <tbody>{{range .States}}<tr><td>{{if .Href}}<a href="{{.Href}}">{{.Name}}</a>{{else}}{{.Name}}{{end}}</td><td class="num">{{if .HasMean}}{{brl .Mean}}{{else}}—{{end}}</td><td class="num">{{.Stations}}</td><td class="num">{{.Ranked}}</td><td>{{template "bulletinCity" .Lowest}}</td><td>{{template "bulletinCity" .Highest}}</td></tr>{{end}}</tbody>
  </table></div>
  {{with .Regional}}<h2>Comparativo da Grande Cuiabá</h2><p>{{.}}</p>{{end}}
  <h2>Como citar</h2>
  <p>{{.Citation}}</p>{{if .Dated}}
  <p class="muted">Este endereço por data sai do ar quando a pesquisa deixa as semanas guardadas pelo portal; por isso a citação usa o endereço permanente do boletim.</p>{{end}}
  <p class="muted">A média da amostra soma o último preço de cada posto e divide pelo número de postos. A pesquisa da ANP cobre parte das cidades e dos postos do país; cidades fora dela não aparecem.</p>
  {{template "modules" .}}
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}. Cálculo Abastevo para as médias da amostra.</p>{{template "updated" .}}</div>
  <div class="links"><a href="/precos/">Preços no Brasil</a>{{if .GasolineHref}}<a href="{{.GasolineHref}}">Gasolina comum por estado</a>{{end}}<a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "comparison"}}{{if .}}<h2>Comparação com a pesquisa anterior</h2>
<div class="table-wrap">
  <table>
    <caption>Pesquisa anterior: {{.PreviousPeriod}}. Variação da amostra completa apenas com os mesmos postos</caption>
    <thead><tr><th scope="col">Combustível</th><th scope="col" class="num">Postos</th><th scope="col" class="num">Mínimo</th><th scope="col" class="num">Máximo</th><th scope="col" class="num">Média da amostra</th><th scope="col">Situação</th></tr></thead>
    <tbody>
      {{range .Rows}}<tr><td>{{.Fuel}}</td><td class="num">{{.PreviousStations}} → {{.CurrentStations}}</td><td class="num">{{.Min}}</td><td class="num">{{.Max}}</td><td class="num">{{.Mean}}</td><td>{{.Situation}}</td></tr>{{end}}
    </tbody>
  </table>
</div>
{{if .Matched}}
<section class="card matched" aria-labelledby="postos-em-comum">
  <h2 id="postos-em-comum">O que mudou nos mesmos postos?</h2>
  <p>Dos postos desta página, {{.Matched.Count}} têm preço de gasolina comum nas duas pesquisas da ANP.</p>
  <dl class="matched-counts" aria-label="Postos por mudança de preço">
    <div><dt>Subiu</dt><dd>{{.Matched.Up}}</dd></div>
    <div><dt>Caiu</dt><dd>{{.Matched.Down}}</dd></div>
    <div><dt>Igual</dt><dd>{{.Matched.Same}}</dd></div>
  </dl>
  {{if .Matched.Result}}
  <h3>{{.Matched.Result}}{{with .Matched.Difference}} de {{brl .}}/L{{end}} na média do grupo</h3>
  <dl class="matched-weeks">
    <div><dt>{{.PreviousPeriod}}</dt><dd>{{brl .Matched.Before}}/L</dd></div>
    <div><dt>{{.CurrentPeriod}}</dt><dd>{{brl .Matched.After}}/L</dd></div>
  </dl>
  <p>Consideramos alta ou queda a partir de 0,5%. A classificação se mantém mesmo retirando um posto de cada vez.</p>
  {{else}}
  <p>De {{.PreviousPeriod}} para {{.CurrentPeriod}}, retirar um único posto muda a conclusão sobre a média. Por isso, mostramos só as contagens.</p>
  {{end}}
  <p class="matched-source">Cálculo do Abastevo com dados da ANP. O resultado vale apenas para esses postos.</p>
</section>
{{else}}<p class="muted">Só calculamos variação quando os postos da amostra são os mesmos nas duas pesquisas.</p>{{end}}{{end}}{{end}}

{{define "faq"}}{{if .}}<h2>Perguntas frequentes</h2>
{{range .}}<h3>{{.Question}}</h3>
<p>{{.Answer}}{{if .LinkHref}} <a href="{{.LinkHref}}">{{.LinkLabel}}</a>.{{end}}</p>
{{end}}{{end}}{{end}}

{{define "ranking"}}<h3>{{.Title}}</h3>
<p class="muted">{{.Population}} {{plural .Population "posto" "postos"}} na amostra.{{if .Truncated}} Exibindo os primeiros; empates no corte: {{.TiesAtCutoff}}.{{end}}</p>
{{if .Rows}}<div class="table-wrap">
  <table>
    <caption>Menores preços encontrados nesta amostra e período; não é preço ao vivo</caption>
    <thead><tr><th scope="col">#</th><th scope="col">Posto</th><th scope="col">Local</th><th scope="col">Status</th><th scope="col" class="num">Preço</th><th scope="col">Coleta</th><th scope="col">Empates</th></tr></thead>
    <tbody>
      {{range .Rows}}<tr>
        <td>{{.Position}}</td>
        <td><a href="/postos/{{.StationID}}/">{{.Name}}</a>{{if .LegalName}}{{template "nameBreak"}}<small class="station-legal-name muted">{{.LegalName}}</small>{{end}}<br><span class="muted">{{.CNPJ}}</span></td>
        <td>{{or .Place "localização não informada"}}</td><td>{{.Status}}</td>
        <td class="num">{{brl .Amount}}</td><td>{{.Collected}}</td>
        <td>{{if gt .TieCount 1}}<span class="tag">{{.TieCount}} no mesmo preço</span>{{else}}—{{end}}</td>
      </tr>{{end}}
    </tbody>
  </table>
</div>{{else}}<div class="notice"><strong>Sem postos nesta amostra.</strong></div>{{end}}{{end}}

{{define "state"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Preços em {{.Name}} ({{.UF}})</h1>
  {{with .Answer}}<p class="lead" data-answer>{{.}}</p>{{end}}
  <p class="{{if .Answer}}muted{{else}}lead{{end}}">Preços encontrados na pesquisa da ANP para os postos com identidade e observação neste estado.</p>{{if .MarketHref}}
  <p><a class="sample-link" href="{{.MarketHref}}">Ver a frota de {{.Name}} no Abastevo Mercado</a></p>{{end}}
  <h2>Resumo por combustível</h2>
  {{template "summary" (summaryTable .Summaries .Period)}}
  {{template "parityLine" .Parity}}
  {{template "comparison" .Comparison}}
  {{if .Rankings}}<h2>Menores preços encontrados na amostra</h2>{{range .Rankings}}{{template "ranking" .}}{{end}}{{else}}<div class="notice"><strong>Sem ranking estadual.</strong></div>{{end}}
  <h2>Municípios</h2>
  {{if .Municipalities}}<div class="grid cards">{{range .Municipalities}}<article class="card"><h3><a href="{{.Href}}">{{.Name}}</a></h3><p>{{.Stations}} {{plural .Stations "posto" "postos"}} na amostra</p>{{if .Insufficient}}<p><span class="tag tag-warn">Amostra insuficiente (mínimo 5)</span></p>{{end}}</article>{{end}}</div>{{else}}<div class="notice"><strong>Sem municípios com resumo.</strong></div>{{end}}
  {{if .NoDataCities}}<section class="link-module"><h2>Cidades sem preço na pesquisa ANP mais recente</h2><p class="muted">Postos cadastrados na ANP, sem observação nesta pesquisa; a ausência não significa preço zero.</p><ul class="link-list">{{range .NoDataCities}}<li><a href="{{.Href}}">Postos em {{.Name}}</a> <span class="muted">{{.Stations}} {{plural .Stations "posto" "postos"}}</span></li>{{end}}</ul></section>{{end}}
  {{template "modules" .}}
  {{template "priceSource" .}}
</main>
{{template "foot" .}}{{end}}

{{define "municipality"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{if .NoData}}Postos de combustíveis em {{.Name}} ({{.UF}}){{else}}Preços de combustíveis em {{.Name}} ({{.UF}}){{end}}</h1>
  {{with .Answer}}<p class="lead" data-answer>{{.}}</p>{{end}}
  <p class="{{if .Answer}}muted{{else}}lead{{end}}">{{.UF}} · IBGE {{.Code}} · {{.Population}} {{plural .Population "posto" "postos"}} na amostra</p>{{if .MarketHref}}
  <p><a class="sample-link" href="{{.MarketHref}}">Ver a frota de {{.Name}} no Abastevo Mercado</a></p>{{end}}
  {{if .NoData}}
  <div class="notice"><strong>Sem preço na pesquisa ANP{{if .Period}} de {{.Period}}{{end}}.</strong><p>Nenhum posto desta cidade tem observação válida nesta pesquisa. A ausência não significa preço zero; veja as cidades próximas com preço ou o histórico de cada posto.</p></div>
  {{else if .Insufficient}}
  <div class="notice"><strong>Amostra insuficiente para um resumo municipal.</strong><p>Há {{.Population}} {{plural .Population "posto" "postos"}} com observação; o mínimo definido é 5. Não exibimos ranking ou média municipal abaixo desse mínimo.</p></div>
  <h2>Postos com observação (sem ranking)</h2>
  <ul class="station-list">{{range .Rows}}<li><a href="/postos/{{.StationID}}/">{{.Name}}</a>{{if .LegalName}}{{template "nameBreak"}}<small class="station-legal-name muted">{{.LegalName}}</small>{{end}} — {{brl .Amount}} · {{.Collected}} · {{.Status}}</li>{{end}}</ul>
  {{else}}
  <h2>Resumo por combustível</h2>
  {{template "summary" (summaryTable .Summaries .Period)}}
  {{with .Detour}}<p><a class="sample-link" href="{{.Href}}">{{.Label}}</a></p>{{end}}
  {{template "parityLine" .Parity}}
  {{template "comparison" .Comparison}}
  <h2>Menores preços encontrados na amostra</h2>
  {{range .Rankings}}{{template "ranking" .}}{{end}}
  {{template "faq" .FAQ}}
  {{end}}
  {{if .Stations}}<section class="link-module"><h2>Postos em {{.Name}}</h2>{{if gt .StationsTotal (len .Stations)}}<p class="muted">Exibindo {{len .Stations}} de {{.StationsTotal}} postos.</p>{{end}}<ul class="link-list">{{range .Stations}}<li><a href="{{.Href}}">{{.Label}}</a>{{if .Note}} <span class="muted">{{.Note}}</span>{{end}}
    {{if .Frequency}}<small class="frequency-link"><a href="{{.Href}}#anp-history">{{frequencyLabel .Frequency}}</a></small>{{end}}</li>{{end}}</ul></section>{{end}}
  {{template "modules" .}}
  {{template "priceSource" .}}
</main>
{{template "foot" .}}{{end}}

{{define "station"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{.Station.Name}}{{if and .City .UF}} <span class="h1-place">– {{.City}} ({{.UF}})</span>{{end}}</h1>
  {{if .Station.Registry}}<p class="station-legal-name muted">Nome no cadastro da ANP: {{.Station.Registry}}</p>{{end}}
  {{if .Station.LegalName}}<p class="station-legal-name muted">{{.Station.LegalName}}</p>{{end}}
  <p class="lead">{{.Station.Place}} · {{.Station.CNPJ}} · <span class="status">{{.Station.Status}}</span></p>
  <div class="grid summary-grid">
    <section class="card">
      <h2>Identidade e endereço</h2>
      <p>{{if .Station.Address}}{{.Station.Address}}{{else}}Endereço não informado{{end}}</p>
      <p class="muted">{{.Station.Location}}. Coordenadas não são exibidas nesta versão.</p>
      <p class="muted">Identificador canônico: {{.Station.ID}}</p>
      {{if .Station.MunicipalityHref}}<p><a href="{{.Station.MunicipalityHref}}">Preços de combustíveis em {{.Station.Municipality}}</a></p>{{else if .Station.StateHref}}<p><a href="{{.Station.StateHref}}">Preços de combustíveis em {{.Station.StateName}}</a></p>{{end}}
      <p class="muted">O status é informado pela fonte; não é um score de qualidade, confiança ou segurança.</p>
    </section>
    <section class="card">
      <h2>Pesquisa de origem</h2>
      <p>ANP — Levantamento de Preços de Combustíveis</p>
      <p>Período: {{if .Period}}{{.Period}}{{else}}sem pesquisa publicada{{end}}</p>
      <p>Publicação Abastevo: {{if .PublishedAt}}{{.PublishedAt}}{{else}}não publicada{{end}}</p>
      <p class="muted">Preços encontrados na amostra; não é preço ao vivo.</p>
    </section>
  </div>
  <h2>Preços encontrados nesta pesquisa</h2>
  {{if .Observations}}<div class="table-wrap"><table>
    <caption>Observações mais recentes por combustível e unidade, com data de coleta</caption>
    <thead><tr><th scope="col">Combustível</th><th scope="col">Unidade</th><th scope="col">Condição</th><th scope="col" class="num">Preço</th><th scope="col">Coleta</th><th scope="col">Fonte</th></tr></thead>
    <tbody>{{range .Observations}}<tr><td>{{.Fuel}}</td><td>{{unitShort .Unit}}</td><td>{{.Condition}}</td><td class="num">{{brl .Amount}}</td><td>{{.Collected}}</td><td>ANP</td></tr>{{end}}</tbody>
  </table></div>{{else}}<div class="notice"><strong>Sem preço ANP nesta pesquisa.</strong><p>O posto pode não ter sido amostrado ou pode não ter uma observação válida no período. A ausência não significa preço zero.</p></div>{{end}}
  {{with .FlexCalculator}}<p><a class="sample-link" href="{{.Href}}">{{.Label}}</a></p>{{end}}
  <div id="anp-history">
    {{with stationFrequency .Frequency}}{{template "gasolineFrequency" .}}{{end}}
  </div>
  <h2>Histórico por pesquisa</h2>
  {{if .Histories}}{{range .Histories}}<h3>{{.Fuel}} · {{unitShort .Unit}}</h3><div class="table-wrap"><table>
    <caption>Uma linha por pesquisa; lacunas não são preço zero</caption>
    <thead><tr><th scope="col">Período da pesquisa</th><th scope="col" class="num">Preço</th><th scope="col">Coleta</th><th scope="col">Situação</th></tr></thead>
    <tbody>{{range .Points}}<tr><td>{{.Period}}</td><td class="num">{{brlPtr .Amount}}</td><td>{{if .Collected}}{{.Collected}}{{else}}—{{end}}</td><td>{{if .Missing}}Sem observação nesta pesquisa{{else}}Observação publicada{{end}}</td></tr>{{end}}</tbody>
  </table></div>{{end}}{{else}}<div class="notice"><strong>Sem histórico publicado.</strong><p>Não há observações anteriores para este posto.</p></div>{{end}}
  {{if .OfficialRecords}}<h2>Registros oficiais vinculados</h2><p class="muted">Vínculo de empresa atual na data da decisão; não é histórico de propriedade. Multa não prova adulteração, culpa ou definitividade.</p><ul class="station-list">{{range .OfficialRecords}}<li><a href="/fiscalizacao/registro/{{.RecordID}}/">{{.Status}}</a>{{if .Proceeding}} — {{.Proceeding}}{{end}}{{if .Amount}} · {{.Amount}}{{end}}{{if .DueOn}} · vencimento {{.DueOn}}{{else if .DecidedOn}} · decisão {{.DecidedOn}}{{end}} · {{.AssociationLabel}}</li>{{end}}</ul>{{if .OfficialMore}}<p class="muted">Há {{.OfficialCount}} registros; exibindo os {{len .OfficialRecords}} mais recentes.</p>{{end}}{{end}}
  <div class="source">
    <p>{{template "anpPriceSource"}}. {{if .Source.URL}}<a href="{{.Source.URL}}">Página oficial da pesquisa</a>.{{end}}</p>
    <p class="muted source-url">Revisão: {{if .Source.Period}}{{.Source.Period}}{{else}}não informada{{end}} · checksum: {{if .Source.Checksum}}{{.Source.Checksum}}{{else}}não informado{{end}} · parser: {{if .Source.ParserVersion}}{{.Source.ParserVersion}}{{else}}não informado{{end}} · importação no Abastevo: {{if .Source.PublishedAt}}{{.Source.PublishedAt}}{{else}}não informada{{end}}</p>
  </div>
  {{template "modules" .}}
  <div class="links"><a href="/consultar/">Voltar à consulta</a><a href="/precos/">Resumo por região</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "fuel"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{.H1}}</h1>
  <p class="lead">Preços encontrados na pesquisa da ANP{{if .Period}} de {{.Period}}{{end}}, em R$ por {{.UnitLabel}}. Não é preço ao vivo nem estatística oficial da ANP.{{if .Synonym}} Também chamado de {{.Synonym}}.{{end}}</p>
  {{if .WeekSummary}}<p class="lead">{{.WeekSummary}}</p>{{end}}
  <div class="notice"><strong>Mesma unidade, mesmo combustível.</strong><p>Esta página compara apenas {{.Label}} em R$ por {{.UnitLabel}}. Mínimo, máximo e dispersão vêm dos postos com observação no período; a amostra não cobre todos os postos.</p></div>
  <h2>Brasil</h2>
  {{template "summary" (summaryTable .National .Period)}}
  {{template "comparison" .Comparison}}{{with .Trend}}{{template "trend" .}}{{end}}
  <h2>Por estado</h2>
  {{if .States}}<div class="table-wrap"><table>
    <caption>{{.Label}} por estado na amostra; R$ por {{.UnitLabel}}</caption>
    <thead><tr><th scope="col">Estado</th><th scope="col" class="num">Amostra</th><th scope="col" class="num">Mínimo</th><th scope="col" class="num">Máximo</th><th scope="col" class="num">Média da amostra</th><th scope="col" class="num">Dispersão</th></tr></thead>
    <tbody>{{range .States}}<tr><td><a href="{{.Href}}">{{.Name}} ({{.UF}})</a></td><td class="num">{{.Stations}} {{plural .Stations "posto" "postos"}}</td><td class="num">{{brl .Min}}</td><td class="num">{{brl .Max}}</td><td class="num">{{if .HasMean}}{{brl .Mean}}{{else}}—{{end}}</td><td class="num">{{brl .Spread}}</td></tr>{{end}}</tbody>
  </table></div>{{else}}<div class="notice"><strong>Sem resumo estadual.</strong></div>{{end}}
  <h2>Cidades com preço na amostra</h2>
  {{if .Cities}}<div class="table-wrap"><table>
    <caption>{{.Label}} por cidade; amostras com menos de 5 postos não mostram mínimo, máximo e média</caption>
    <thead><tr><th scope="col">Cidade</th><th scope="col" class="num">Amostra</th><th scope="col" class="num">Mínimo</th><th scope="col" class="num">Máximo</th><th scope="col" class="num">Média da amostra</th></tr></thead>
    <tbody>{{range .Cities}}<tr><td><a href="{{.Href}}">{{.Name}} ({{.UF}})</a></td><td class="num">{{.Stations}} {{plural .Stations "posto" "postos"}}</td>{{if .Insufficient}}<td colspan="3"><span class="tag tag-warn">amostra pequena</span></td>{{else}}<td class="num">{{brl .Min}}</td><td class="num">{{brl .Max}}</td><td class="num">{{if .HasMean}}{{brl .Mean}}{{else}}—{{end}}</td>{{end}}</tr>{{end}}</tbody>
  </table></div>{{else}}<div class="notice"><strong>Sem cidades com resumo.</strong></div>{{end}}
  {{template "faq" .FAQ}}
  {{if .Others}}<h2>Outros combustíveis</h2><ul class="station-list">{{range .Others}}<li><a href="{{.Href}}">Preço {{if eq .Code "GASOLINE_REGULAR" "GASOLINE_ADDITIVED" "GASOLINE_PREMIUM_GRADE"}}da{{else}}do{{end}} {{.Label}} por estado</a></li>{{end}}</ul>{{end}}
  {{template "modules" .}}
  {{template "priceSource" .}}
  <div class="links"><a href="/precos/">Preços no Brasil</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "fuelBudget"}}{{with .Budget}}
  <section class="matched" aria-labelledby="orcamento" data-fuel-budget="{{.Prices}}">
    <h2 id="orcamento">Quanto reservar para abastecer?</h2>
    <p class="muted">A ANP pesquisou {{.Total}} postos de {{$.Period}}. Os preços podem ter mudado.</p>
    <div data-budget-controls hidden>
      <div class="grid summary-grid">
        <div><label for="litros">Litros inteiros (1 a 1.000)</label>
          <input id="litros" data-litres type="text" inputmode="numeric" autocomplete="off" value="40" aria-describedby="orcamento-erro"></div>
        <div><label for="valor">Meu orçamento em R$ (opcional)</label>
          <input id="valor" data-amount type="text" inputmode="decimal" autocomplete="off" placeholder="Ex. 250,00" aria-describedby="orcamento-erro"></div>
      </div>
    </div>
    <div aria-live="polite" aria-atomic="true">
      <p id="orcamento-erro" data-budget-error hidden></p>
      <p class="notice" data-budget-check hidden></p>
      <div data-budget-examples>
        <h3>Valores para <span data-volume>40 L</span></h3>
        <div class="grid summary-grid">
          <div class="card">
            <h3>Pela média da amostra</h3>
            <strong class="price" data-mean-cost>{{.Mean.Cost}}</strong>
            <p>{{brl .Mean.Price}}/L · <span data-mean-count>{{.Mean.Count}} de {{.Total}} postos</span></p>
          </div>
          <div class="card">
            <h3>Para cobrir pelo menos 90%</h3>
            <strong class="price" data-limit-cost>{{.Limit.Cost}}</strong>
            <p>{{brl .Limit.Price}}/L · <span data-limit-count>{{.Limit.Count}} de {{.Total}} postos</span></p>
          </div>
        </div>
      </div>
    </div>
    {{if $.Stations}}<p><a class="sample-link" href="#postos-pesquisados">Ver postos e preços da pesquisa</a></p>{{end}}
    <p class="matched-source">Cálculo do Abastevo com dados da ANP. A segunda referência usa o menor preço que cobria ao menos 9 em cada 10 postos da amostra, incluindo empates. Confira o preço na bomba.</p>
  </section>
{{end}}{{end}}

{{define "fuelArea"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{.H1}}</h1>
  <p class="lead">{{.Lead}}</p>
  {{if .WeekSummary}}<p class="lead">{{.WeekSummary}}</p>{{end}}
  <h2>Resumo da amostra</h2>
  {{template "summary" (summaryTable .Summary .Period)}}
  {{with .Detour}}<p><a class="sample-link" href="{{.Href}}">{{.Label}}</a></p>{{end}}
  {{template "fuelBudget" .}}
  {{template "comparison" .Comparison}}{{with .Trend}}{{template "trend" .}}{{end}}
  {{with .CityHistory}}<details><summary>Histórico mensal na cidade</summary>
  <p>Fonte: ANP. Cálculo Abastevo com todos os postos pesquisados na cidade. A amostra pode mudar a cada semana.</p>
  {{template "historyMonths" .}}</details>{{end}}
  {{if .Stations}}<h2{{if .Budget}} id="postos-pesquisados"{{end}}>Postos com preço nesta pesquisa</h2>
  {{if .Budget}}<p class="notice" data-budget-guide hidden></p>{{end}}
  <p class="muted">{{.StationsTotal}} {{plural .StationsTotal "posto" "postos"}} na amostra.{{if gt .StationsTotal (len .Stations)}} Exibindo {{len .Stations}} de {{.StationsTotal}} postos, pelos menores preços.{{end}}</p>
  <div class="table-wrap"><table>
    <caption>Preços encontrados nesta amostra e período; não é preço ao vivo</caption>
    <thead><tr><th scope="col">#</th><th scope="col">Posto</th><th scope="col" class="num">Preço</th><th scope="col">Bairro</th><th scope="col">Coleta</th><th scope="col">Empates</th></tr></thead>
    <tbody>{{range .Stations}}<tr><td>{{.Position}}</td><td><a href="/postos/{{.StationID}}/">{{.Name}}</a>{{if .LegalName}}{{template "nameBreak"}}<small class="station-legal-name muted">{{.LegalName}}</small>{{end}}
      {{if .Frequency}}<small class="frequency-link"><a href="/postos/{{.StationID}}/#anp-history">{{frequencyLabel .Frequency}}</a></small>{{end}}</td>
      <td class="num">{{brl .Amount}}</td><td>{{if .District}}{{.District}}{{else}}—{{end}}</td><td>{{.Collected}}</td><td>{{if gt .TieCount 1}}<span class="tag">{{.TieCount}} no mesmo preço</span>{{else}}—{{end}}</td></tr>{{end}}</tbody>
  </table></div>{{end}}
  {{if .History}}<h2>Histórico por pesquisa</h2>
  <div class="table-wrap"><table>
    <caption>Uma linha por pesquisa; lacunas não são preço zero</caption>
    <thead><tr><th scope="col">Período da pesquisa</th><th scope="col" class="num">Amostra</th><th scope="col" class="num">Mínimo</th><th scope="col" class="num">Máximo</th><th scope="col" class="num">Média da amostra</th></tr></thead>
    <tbody>{{range .History}}<tr><td>{{.Period}}</td>{{if .Missing}}<td colspan="4">Sem observação nesta pesquisa</td>{{else}}<td class="num">{{.Stations}} {{plural .Stations "posto" "postos"}}</td><td class="num">{{brl .Min}}</td><td class="num">{{brl .Max}}</td><td class="num">{{if .HasMean}}{{brl .Mean}}{{else}}—{{end}}</td>{{end}}</tr>{{end}}</tbody>
  </table></div>{{end}}
  {{if .Cities}}<h2>{{.CitiesTitle}}</h2>
  <div class="table-wrap"><table>
    <caption>Amostras com menos de 5 postos não mostram mínimo, máximo e média</caption>
    <thead><tr><th scope="col">Cidade</th><th scope="col" class="num">Amostra</th><th scope="col" class="num">Mínimo</th><th scope="col" class="num">Máximo</th><th scope="col" class="num">Média da amostra</th></tr></thead>
    <tbody>{{range .Cities}}<tr><td><a href="{{.Href}}">{{.Name}} ({{.UF}})</a></td><td class="num">{{.Stations}} {{plural .Stations "posto" "postos"}}</td>{{if .Insufficient}}<td colspan="3"><span class="tag tag-warn">amostra pequena</span></td>{{else}}<td class="num">{{brl .Min}}</td><td class="num">{{brl .Max}}</td><td class="num">{{if .HasMean}}{{brl .Mean}}{{else}}—{{end}}</td>{{end}}</tr>{{end}}</tbody>
  </table></div>{{end}}
  {{if .Rankings}}<h2>Menores preços encontrados na amostra</h2>{{range .Rankings}}{{template "ranking" .}}{{end}}{{end}}
  {{if .Context}}<h2>{{.ContextTitle}}</h2>
  <ul class="station-list">{{range .Context}}<li><a href="{{.Href}}">{{.Label}}</a> — {{brl .Min}} a {{brl .Max}} em {{.Stations}} {{plural .Stations "posto" "postos"}}{{if .HasMean}}, média da amostra {{brl .Mean}}{{end}}</li>{{end}}</ul>{{end}}
  {{template "faq" .FAQ}}
  {{template "modules" .}}
  {{template "priceSource" .}}
  <div class="links"><a href="/precos/">Preços no Brasil</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "dados"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Baixar dados públicos</h1>
  <p class="lead">CSV e manifesto derivados da pesquisa ANP mais recente. Amostra datada, sem preço ao vivo.</p>
  <p>As condições e os direitos de uso dos dados estão nas <a href="#notas">notas</a>.</p>
  <h2 id="enderecos-estaveis">Endereços estáveis</h2>
  <p>O endereço não muda. O conteúdo muda a cada pesquisa.</p>
  <ul class="station-list">
    {{range .Stable}}<li><a href="{{.Href}}">{{.Label}}</a>{{if .Rows}}, {{.Rows}} linhas{{end}}</li>{{end}}
  </ul>
  <h2>Arquivos desta versão</h2>
  <p class="muted">Versão: {{.Release}} · Pesquisa: {{if .Period}}{{.Period}}{{else}}sem pesquisa publicada{{end}}</p>
  <ul class="station-list">
    {{range .Files}}<li><a href="{{.Href}}">{{.Label}}</a> — {{.Rows}} linhas · {{.Bytes}} bytes</li>{{end}}
    <li><a href="{{.Manifest.Href}}">{{.Manifest.Label}}</a> — hashes, contagens e notas</li>
  </ul>
  <h2 id="notas">Notas</h2>
  <ul>{{range .Notes}}<li>{{.}}</li>{{end}}</ul>
  {{template "priceSource" .}}
  {{template "modules" .}}
  <div class="links"><a href="/curiosidades/">Perguntas aprovadas</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "fiscalizacaoRecord"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{.Record.Status}}</h1>
  <p class="lead">CNPJ {{.Record.CNPJ}} · {{.Record.AssociationLabel}}</p>
  <div class="grid summary-grid">
    <section class="card"><h2>Vínculo</h2>{{if .Record.StationHref}}<p><a href="{{.Record.StationHref}}">{{.Record.StationName}}</a>{{if .Record.StationLegalName}}{{template "nameBreak"}}<small class="station-legal-name muted">{{.Record.StationLegalName}}</small>{{end}}</p>{{else}}<p>{{.Record.AssociationLabel}}.</p>{{end}}<p class="muted">{{.Record.AssociationReason}}</p><p class="muted">Vínculo de empresa atual na data da decisão; não é histórico de propriedade.</p></section>
    <section class="card"><h2>Fonte e datas</h2><p>Edição {{.Manifest.Edition}} · período {{.Manifest.SourcePeriod}}</p><p>Extração: {{if .Record.ExtractionMonth}}{{.Record.ExtractionMonth}}{{else}}não informada{{end}}</p><p>Publicação Abastevo: {{.PublishedAt}}</p><p class="muted">Fonte: ANP, multas aplicadas.</p></section>
  </div>
  <h2>Dados do registro</h2>
  <div class="card">
    <p><strong>CNPJ:</strong> {{.Record.CNPJ}}</p>
    <p><strong>Status da fonte:</strong> {{.Record.Status}}</p>
    <p><strong>Processo:</strong> {{if .Record.Proceeding}}{{.Record.Proceeding}}{{else}}não informado{{end}}</p>
    <p><strong>Valor informado:</strong> {{if .Record.Amount}}{{.Record.Amount}}{{else}}não informado{{end}}</p>
    <p><strong>Vencimento:</strong> {{if .Record.DueOn}}{{.Record.DueOn}}{{else}}não informado{{end}}</p>
    <p><strong>Decisão:</strong> {{if .Record.DecidedOn}}{{.Record.DecidedOn}}{{else}}não informada{{end}}</p>
    <p><strong>As-of:</strong> {{if .Record.AsOf}}{{.Record.AsOf}}{{else}}não informado{{end}}</p>
    {{if .Record.OccurredOn}}<p><strong>Ocorrência:</strong> {{.Record.OccurredOn}}</p>{{end}}
    <p><strong>Referência de evidência:</strong> {{.Record.Evidence}}</p>
  </div>
  <div class="notice"><strong>Limites do registro</strong><p>Uma multa ou ação não prova adulteração, interdição atual ou culpa definitiva. O vencimento não é a data da ocorrência nem prova de propriedade. Ausência de registro não é certidão negativa. O vínculo é a decisão de empresa atual na data indicada, não um histórico de propriedade.</p></div>
  <div class="source"><p data-citation>{{template "anpFinesSource"}}, edição {{.Manifest.Edition}}. Organização: Abastevo.{{template "citationAddress" .}}</p>{{if .Record.SourceURL}}<p><a href="{{.Record.SourceURL}}">Página oficial da fonte</a>.</p>{{end}}<p class="muted source-url">Revisão {{.Record.RevisionID}} · lease {{.Record.LeaseID}} · checksum {{.Record.SourceChecksum}} · publicação {{.Manifest.PublishedAt}}.</p></div>
  <div class="links"><a href="/fiscalizacao/">Voltar à fiscalização</a><a href="/metodologia/">Metodologia e fontes</a>{{if .OfficialOnly}}{{else}}<a href="/consultar/">Consultar preços</a>{{end}}</div>
</main>
{{template "foot" .}}{{end}}

{{define "forumList"}}<ul class="station-list forum-list">{{range .}}<li data-forum-item><a href="{{.Route}}">{{.Title}}</a> <span class="muted">{{.CategoryName}} · {{.Day}}</span>{{if .Excerpt}}<br><span class="muted">{{.Excerpt}}</span>{{end}}</li>{{end}}</ul>{{end}}

{{define "forumCategory"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <p class="eyebrow">Fórum abastevo</p>
  <h1>{{.Name}}</h1>
  {{if .Summary}}<p class="lead">{{.Summary}}</p>{{end}}
  <h2>Publicações</h2>
  {{template "forumList" .Posts}}
  {{if .Truncated}}<p class="muted">Exibindo as {{len .Posts}} publicações mais recentes de {{.Total}}.</p>{{end}}
  {{template "modules" .}}
  <div class="links"><a href="/forum/">Todas as publicações do fórum</a><a href="/precos/">Preços por região</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "forumPost"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap post-page">{{template "forumReading" .Reading}}</main>
{{template "foot" .}}{{end}}

{{define "notfound"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Página não encontrada</h1>
  <p class="lead">A página ou o posto solicitado não existe neste portal estático.</p>
  <div class="notice"><strong>O que fazer</strong><p>Volte à {{if .OfficialOnly}}fiscalização{{else}}consulta{{end}} para navegar {{if .OfficialOnly}}pelos registros oficiais{{else}}pelos estados e postos com observação{{end}}. Um UUID desconhecido não é redirecionado para outro posto.</p></div>
  <div class="links">{{if .OfficialOnly}}<a href="/fiscalizacao/">Fiscalização</a>{{else}}<a href="/consultar/">Consultar preços</a>{{end}}<a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}
`

// trendTemplate is the year of the series on the pages of one fuel, in every
// language (B-BR-HIST-18). Presentation attributes style it, so the style
// sheet and the pages without it do not change.
const trendTemplate = `{{define "trend"}}
  <section class="price-trend" data-price-trend>
    <h2>{{.Title}}</h2>
    <p class="muted">{{.Basis}}</p>
    <p>{{.Period}} {{.Unit}}</p>
    <svg role="img" aria-label="{{.Summary}}" width="100%" height="220" fill="currentColor" font-size="13">
      <text x="0" y="14">{{.Top}}</text>
      <svg x="0" y="20" width="100%" height="170" viewBox="0 0 1000 170" preserveAspectRatio="none" overflow="visible" fill="none">
        <path d="M0 8H1000M0 162H1000" stroke="#e2e2e2" vector-effect="non-scaling-stroke"/>
        <path d="{{.Line}}" stroke="#007a4b" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke"/>
        <path d="{{.Dots}}" stroke="#007a4b" stroke-width="6" stroke-linecap="round" vector-effect="non-scaling-stroke"/>
      </svg>
      <text x="0" y="202">{{.Bottom}}</text>
      <text x="0" y="218">{{.FromDate}}</text>
      <text x="100%" y="218" text-anchor="end">{{.ToDate}}</text>
    </svg>
    <p>{{.Latest}} {{.Low}} {{.High}} {{.Change}}</p>
  </section>{{end}}`
