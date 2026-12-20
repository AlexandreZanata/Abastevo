package portalgen

const templates = `
{{define "tabIcons"}}{{if .HasLanding}}
  {{if not .Landing}}<link rel="preload" as="font" type="font/woff2" href="/assets/fonts/manrope-latin-wght.a30ddcd3.woff2" crossorigin>
  <link rel="preload" as="font" type="font/woff2" href="/assets/fonts/source-sans-3-latin-wght.19143dca.woff2" crossorigin>
  <link rel="stylesheet" href="/assets/language-picker.0b779891.css">
  <script type="module" src="/assets/language-picker.0a6803bb.js"></script>{{end}}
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
<body>
  <a class="skip" href="#conteudo">Pular para o conteúdo</a>
  <header class="topbar">
    <div class="wrap topbar-inner">
      <a class="brand" href="{{if .HasLanding}}{{.Landing}}/{{else if .OfficialOnly}}/fiscalizacao/{{else}}/consultar/{{end}}" aria-label="abastevo — início"><span class="brand-logo" aria-hidden="true"></span><span class="brand-wordmark">abastevo</span></a>
      <nav class="topnav" aria-label="Navegação principal">
        {{if .OfficialOnly}}<a href="/fiscalizacao/">Fiscalização</a>{{else}}<a href="/consultar/">Consultar</a>{{end}}
        {{if .HasLanding}}<a href="{{.Landing}}/#aplicativo">Aplicativo</a>
        <a href="{{.Landing}}/como-usar/">Como usar</a>
        <a href="{{.Landing}}/guias/">Guias</a>
        <a href="{{.Landing}}/ferramentas/">Ferramentas</a>
        <a href="{{.Landing}}/revendas/">Revendas</a>{{else}}<a href="/metodologia/">Metodologia</a>{{end}}
      </nav>
      <div class="topbar-actions">
        <a class="topbar-link" href="https://github.com/AlexandreZanata/abastevo" target="_blank" rel="noopener" aria-label="Ver no GitHub — Código com atribuição visível"><svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .3a12 12 0 0 0-3.8 23.4c.6.1.8-.3.8-.6v-2c-3.3.7-4-1.6-4-1.6-.6-1.4-1.4-1.8-1.4-1.8-1.1-.7.1-.7.1-.7 1.2.1 1.8 1.2 1.8 1.2 1.1 1.8 2.8 1.3 3.5 1 .1-.8.4-1.3.8-1.6-2.7-.3-5.5-1.3-5.5-5.9 0-1.3.5-2.4 1.2-3.2-.1-.3-.5-1.5.1-3.2 0 0 1-.3 3.3 1.2a11.5 11.5 0 0 1 6 0c2.3-1.5 3.3-1.2 3.3-1.2.6 1.7.2 2.9.1 3.2.8.8 1.2 1.9 1.2 3.2 0 4.6-2.8 5.6-5.5 5.9.4.4.8 1.1.8 2.2v3.3c0 .3.2.7.8.6A12 12 0 0 0 12 .3"/></svg><span class="hide-sm">GitHub</span></a>
        {{if .OfficialOnly}}<a class="pill-light hide-sm" href="/fiscalizacao/">Fiscalização</a>{{else}}<a class="pill-light hide-sm" href="/consultar/">Consultar dados</a>{{end}}
        {{template "languagePicker" (languagePicker .Route)}}
        <details class="nav-toggle" name="landing-header">
          <summary class="nav-button" aria-label="Abrir menu de navegação"><span aria-hidden="true"></span></summary>
          <nav class="site-nav" aria-label="Menu">
            {{if .OfficialOnly}}<a href="/fiscalizacao/">Fiscalização</a>{{else}}<a href="/consultar/">Consultar dados</a>
            <a href="/precos/">Preços</a>
            <a href="/fiscalizacao/">Fiscalização</a>{{if .HasForum}}
            <a href="/forum/">Fórum</a>{{end}}{{end}}
            <a href="/metodologia/">Metodologia</a>
            {{if .HasLanding}}<a href="{{.Landing}}/#aplicativo">Aplicativo</a>
            <a href="{{.Landing}}/como-usar/">Como usar</a>
            <a href="{{.Landing}}/guias/">Guias</a>
            <a href="{{.Landing}}/ferramentas/">Ferramentas</a>
            <a href="{{.Landing}}/revendas/">Revendas</a>{{end}}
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
  {{if .ScriptURL}}<script type="module" src="{{.ScriptURL}}" defer></script>{{end}}
</body>
</html>{{end}}

{{define "modules"}}{{with playInvite .}}
<aside class="app-invite" aria-labelledby="app-invite-title">
  <div><strong id="app-invite-title">{{.Title}}</strong><p>{{.Body}}</p></div>
  <a href="{{.Href}}" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">{{.Action}}</a>
</aside>
{{end}}{{range .Modules}}{{if .Links}}<section class="link-module">
  <h2>{{.Title}}</h2>
  <ul class="link-list">{{range .Links}}<li><a href="{{.Href}}">{{.Label}}</a>{{if .Note}} <span class="muted">{{.Note}}</span>{{end}}</li>{{end}}</ul>
</section>{{end}}{{end}}{{end}}

{{define "crumbs"}}{{if gt (len .Breadcrumbs) 1}}<nav class="wrap breadcrumbs" aria-label="Trilha de navegação">{{range $i, $c := .Breadcrumbs}}{{if $i}} · {{end}}{{if $c.Current}}<span aria-current="page">{{$c.Label}}</span>{{else}}<a href="{{$c.Href}}">{{$c.Label}}</a>{{end}}{{end}}</nav>{{end}}{{end}}

{{define "summary"}}{{if .}}<div class="table-wrap">
  <table>
    <caption>Resumo por combustível; amostra, observações de origem e média da amostra (cálculo abastevo)</caption>
    <thead>
      <tr><th scope="col">Combustível</th><th scope="col">Unidade</th><th scope="col" class="num">Amostra</th><th scope="col" class="num">Observações</th><th scope="col" class="num">Mínimo</th><th scope="col" class="num">Máximo</th><th scope="col" class="num">Média da amostra</th><th scope="col" class="num">Dispersão</th><th scope="col">Amostra</th></tr>
    </thead>
    <tbody>
      {{range .}}<tr>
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

{{define "anpPriceSource"}}<strong>Fonte:</strong> <a href="https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/serie-historica-de-precos-de-combustiveis">ANP</a> — Levantamento de Preços de Combustíveis{{end}}
{{define "anpFinesSource"}}<strong>Fonte:</strong> <a href="https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos">ANP</a> — multas aplicadas{{end}}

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
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}. Cálculo Abastevo para as médias da amostra e para a relação.</p></div>
  <div class="links"><a href="/precos/">Preços no Brasil</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "bulletinCities"}}<div class="table-wrap"><table>
    <caption>Gasolina comum, média da amostra por litro; só cidades com pelo menos 5 postos</caption>
    <thead><tr><th scope="col" class="num">Posição</th><th scope="col">Cidade</th><th scope="col" class="num">Média da amostra</th><th scope="col" class="num">Postos</th></tr></thead>
    <tbody>{{range .}}<tr><td class="num">{{.Position}}</td><td><a href="{{.Href}}">{{.Label}}</a></td><td class="num">{{brl .Mean}}</td><td class="num">{{.Stations}}</td></tr>{{end}}</tbody>
  </table></div>{{end}}

{{define "bulletinCity"}}{{with .}}<a href="{{.Href}}">{{.Name}}</a> — {{brl .Mean}}{{else}}—{{end}}{{end}}

{{define "bulletin"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Boletim da gasolina: menor e maior média por estado</h1>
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
    <tbody>{{range .States}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td class="num">{{if .HasMean}}{{brl .Mean}}{{else}}—{{end}}</td><td class="num">{{.Stations}}</td><td class="num">{{.Ranked}}</td><td>{{template "bulletinCity" .Lowest}}</td><td>{{template "bulletinCity" .Highest}}</td></tr>{{end}}</tbody>
  </table></div>
  {{with .Regional}}<h2>Comparativo da Grande Cuiabá</h2><p>{{.}}</p>{{end}}
  <h2>Como citar</h2>
  <p>{{.Citation}}</p>
  <p class="muted">A média da amostra soma o último preço de cada posto e divide pelo número de postos. A pesquisa da ANP cobre parte das cidades e dos postos do país; cidades fora dela não aparecem.</p>
  {{template "modules" .}}
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}. Cálculo Abastevo para as médias da amostra.</p></div>
  <div class="links"><a href="/precos/">Preços no Brasil</a>{{if .GasolineHref}}<a href="{{.GasolineHref}}">Gasolina comum por estado</a>{{end}}<a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "comparison"}}{{if .}}<h2>Comparação com a pesquisa anterior</h2>
<div class="table-wrap">
  <table>
    <caption>Pesquisa anterior: {{.PreviousPeriod}}. Variação apenas com a mesma amostra de postos</caption>
    <thead><tr><th scope="col">Combustível</th><th scope="col" class="num">Postos</th><th scope="col" class="num">Mínimo</th><th scope="col" class="num">Máximo</th><th scope="col" class="num">Média da amostra</th><th scope="col">Situação</th></tr></thead>
    <tbody>
      {{range .Rows}}<tr><td>{{.Fuel}}</td><td class="num">{{.PreviousStations}} → {{.CurrentStations}}</td><td class="num">{{.Min}}</td><td class="num">{{.Max}}</td><td class="num">{{.Mean}}</td><td>{{.Situation}}</td></tr>{{end}}
    </tbody>
  </table>
</div>
<p class="muted">Só calculamos variação quando os postos da amostra são os mesmos nas duas pesquisas.</p>{{end}}{{end}}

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
        <td><a href="/postos/{{.StationID}}/">{{.Name}}</a>{{if .LegalName}}<small class="station-legal-name muted">{{.LegalName}}</small>{{end}}<br><span class="muted">{{.CNPJ}}</span></td>
        <td>{{.Place}}</td><td>{{.Status}}</td>
        <td class="num">{{brl .Amount}}</td><td>{{.Collected}}</td>
        <td>{{if gt .TieCount 1}}<span class="tag">{{.TieCount}} no mesmo preço</span>{{else}}—{{end}}</td>
      </tr>{{end}}
    </tbody>
  </table>
</div>{{else}}<div class="notice"><strong>Sem postos nesta amostra.</strong></div>{{end}}{{end}}

{{define "consultar"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Consultar preços de combustíveis</h1>
  <p class="lead">Preços encontrados na pesquisa da ANP, com período, fonte e amostra. Não é preço ao vivo.</p>
  <form class="finder-form" data-portal-finder data-shard-base="/dados/busca/" data-release="{{.SearchRelease}}" action="/consultar/" method="get" role="search">
    <label for="portal-q">Buscar posto, CNPJ, cidade ou estado</label>
    <div class="finder">
      <input id="portal-q" name="q" data-finder-input type="search" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="portal-suggestions" placeholder="Ex.: Shell, 04.218.406/0001-04, Sorriso ou Mato Grosso">
      <button class="button" type="submit">Buscar</button>
      <ul id="portal-suggestions" class="suggestions" role="listbox" aria-label="Sugestões" data-finder-suggestions hidden></ul>
    </div>
    <div class="scope-chip" data-finder-scope hidden></div>
    <p class="muted" data-finder-status role="status" aria-live="polite">Digite o nome do posto, parte do CNPJ, uma cidade ou um estado. A busca cobre todo o Brasil.</p>
    <ul class="station-list" data-finder-results aria-label="Resultados da busca"></ul>
  </form>
  <noscript><p class="muted">A busca interativa requer JavaScript. Use a navegação por estado abaixo.</p></noscript>
  <h2>Estados com resumo</h2>
  {{if .States}}<div class="grid cards">{{range .States}}<article class="card"><h3><a href="{{.Href}}">{{.Name}} ({{.Code}})</a></h3><p>{{.Stations}} {{plural .Stations "posto" "postos"}} na amostra · {{.Fuels}} combustíveis/unidades</p></article>{{end}}</div>{{else}}<div class="notice"><strong>Sem preços nesta publicação.</strong><p>A pesquisa mais recente não tem observações publicadas.</p></div>{{end}}
  <h2>Resumo nacional</h2>
  {{template "summary" .National}}
  {{template "modules" .}}
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}.</p></div>
</main>
{{template "foot" .}}{{end}}

{{define "precos"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Preços de combustíveis na pesquisa da ANP</h1>
  <p class="lead">Resumo derivado dos preços de posto da pesquisa mais recente. Não é uma estatística oficial da ANP nem um preço ao vivo.</p>
  <div class="notice"><strong>Leia a amostra antes do número.</strong><p>Mínimo, máximo e dispersão vêm dos postos com observação no período. A amostra não cobre todos os postos e um valor histórico não é uma oferta atual.</p></div>
  {{if .SearchFuels}}<section class="explorer" data-portal-prices data-prices-state="loading" data-shard-base="/dados/busca/" data-release="{{.SearchRelease}}" aria-labelledby="explorar-precos">
    <h2 id="explorar-precos">Explorar preços por combustível</h2>
    <div class="form-row">
      <div><label for="prices-fuel">Combustível</label><select id="prices-fuel" data-prices-fuel>{{range .SearchFuels}}<option value="{{.Code}}">{{.Label}} ({{.Count}} postos)</option>{{end}}</select></div>
      <div><label for="prices-order">Ordem</label><select id="prices-order" data-prices-order><option value="asc">Menor preço primeiro</option><option value="desc">Maior preço primeiro</option></select></div>
      <div class="finder"><label for="prices-q">Posto, CNPJ, cidade ou estado</label><input id="prices-q" data-finder-input type="search" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="prices-suggestions" placeholder="Ex.: Sorriso, Paraná ou Ipiranga"><ul id="prices-suggestions" class="suggestions" role="listbox" aria-label="Sugestões" data-finder-suggestions hidden></ul></div>
    </div>
    <div class="scope-chip" data-finder-scope hidden></div>
    <p class="muted" data-prices-status role="status" aria-live="polite">A busca interativa requer JavaScript; os resumos abaixo funcionam sem ela.</p>
    <div class="table-wrap" data-prices-results role="region" aria-labelledby="prices-caption"><table data-prices-table hidden><caption id="prices-caption">Preço de cada posto na pesquisa ANP mais recente; não é preço ao vivo</caption><thead><tr><th scope="col">Posto</th><th scope="col">Cidade/UF</th><th scope="col" class="num">Preço</th><th scope="col">Coleta</th></tr></thead><tbody data-prices-body></tbody></table></div>
  </section>{{end}}
  <h2>Brasil</h2>
  {{template "summary" .National}}
  {{if .FuelHubs}}<h2>Preço por combustível</h2>
  <ul class="station-list">{{range .FuelHubs}}<li><a href="{{.Href}}">Preço {{if eq .Code "GASOLINE_REGULAR" "GASOLINE_ADDITIVED" "GASOLINE_PREMIUM_GRADE"}}da{{else}}do{{end}} {{.Label}} por estado</a> — {{brl .Min}} a {{brl .Max}} por {{unitShort .Unit}} na amostra nacional</li>{{end}}{{if .ParityHref}}<li><a href="{{.ParityHref}}">Etanol ou gasolina por estado e cidade</a> — relação entre as médias da amostra</li>{{end}}{{if .BulletinHref}}<li><a href="{{.BulletinHref}}">Boletim da gasolina por estado</a> — cidade com a menor e com a maior média em cada estado</li>{{end}}</ul>{{end}}
  <h2>Menores preços encontrados na amostra</h2>
  {{if .Rankings}}{{range .Rankings}}{{template "ranking" .}}{{end}}{{else}}<div class="notice"><strong>Sem ranking nacional.</strong><p>Não há postos suficientes para este recorte.</p></div>{{end}}
  <h2>Estados</h2>
  {{if .States}}<div class="grid cards">{{range .States}}<article class="card"><h3><a href="{{.Href}}">{{.Name}} ({{.Code}})</a></h3><p>{{.Stations}} {{plural .Stations "posto" "postos"}} na amostra · {{.Fuels}} combustíveis/unidades</p></article>{{end}}</div>{{else}}<div class="notice"><strong>Sem resumo estadual.</strong></div>{{end}}
  {{template "modules" .}}
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}.</p></div>
</main>
{{template "foot" .}}{{end}}

{{define "state"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Preços em {{.Name}} ({{.UF}})</h1>
  <p class="lead">Preços encontrados na pesquisa da ANP para os postos com identidade e observação neste estado.</p>
  <h2>Resumo por combustível</h2>
  {{template "summary" .Summaries}}
  {{template "parityLine" .Parity}}
  {{template "comparison" .Comparison}}
  {{if .Rankings}}<h2>Menores preços encontrados na amostra</h2>{{range .Rankings}}{{template "ranking" .}}{{end}}{{else}}<div class="notice"><strong>Sem ranking estadual.</strong></div>{{end}}
  <h2>Municípios</h2>
  {{if .Municipalities}}<div class="grid cards">{{range .Municipalities}}<article class="card"><h3><a href="{{.Href}}">{{.Name}}</a></h3><p>{{.Stations}} {{plural .Stations "posto" "postos"}} na amostra</p>{{if .Insufficient}}<p><span class="tag tag-warn">Amostra insuficiente (mínimo 5)</span></p>{{end}}</article>{{end}}</div>{{else}}<div class="notice"><strong>Sem municípios com resumo.</strong></div>{{end}}
  {{if .NoDataCities}}<section class="link-module"><h2>Cidades sem preço na pesquisa ANP mais recente</h2><p class="muted">Postos cadastrados na ANP, sem observação nesta pesquisa; a ausência não significa preço zero.</p><ul class="link-list">{{range .NoDataCities}}<li><a href="{{.Href}}">Postos em {{.Name}}</a> <span class="muted">{{.Stations}} {{plural .Stations "posto" "postos"}}</span></li>{{end}}</ul></section>{{end}}
  {{template "modules" .}}
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}.</p></div>
</main>
{{template "foot" .}}{{end}}

{{define "municipality"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{if .NoData}}Postos de combustíveis em {{.Name}} ({{.UF}}){{else}}Preços de combustíveis em {{.Name}} ({{.UF}}){{end}}</h1>
  <p class="lead">{{.UF}} · IBGE {{.Code}} · {{.Population}} {{plural .Population "posto" "postos"}} na amostra</p>
  {{if .NoData}}
  <div class="notice"><strong>Sem preço na pesquisa ANP{{if .Period}} de {{.Period}}{{end}}.</strong><p>Nenhum posto desta cidade tem observação válida nesta pesquisa. A ausência não significa preço zero; veja as cidades próximas com preço ou o histórico de cada posto.</p></div>
  {{else if .Insufficient}}
  <div class="notice"><strong>Amostra insuficiente para um resumo municipal.</strong><p>Há {{.Population}} {{plural .Population "posto" "postos"}} com observação; o mínimo definido é 5. Não exibimos ranking ou média municipal abaixo desse mínimo.</p></div>
  <h2>Postos com observação (sem ranking)</h2>
  <ul class="station-list">{{range .Rows}}<li><a href="/postos/{{.StationID}}/">{{.Name}}</a>{{if .LegalName}}<small class="station-legal-name muted">{{.LegalName}}</small>{{end}} — {{brl .Amount}} · {{.Collected}} · {{.Status}}</li>{{end}}</ul>
  {{else}}
  <h2>Resumo por combustível</h2>
  {{template "summary" .Summaries}}
  {{with .Detour}}<p><a class="sample-link" href="{{.Href}}">{{.Label}}</a></p>{{end}}
  {{template "parityLine" .Parity}}
  {{template "comparison" .Comparison}}
  <h2>Menores preços encontrados na amostra</h2>
  {{range .Rankings}}{{template "ranking" .}}{{end}}
  {{template "faq" .FAQ}}
  {{end}}
  {{if .Stations}}<section class="link-module"><h2>Postos em {{.Name}}</h2>{{if gt .StationsTotal (len .Stations)}}<p class="muted">Exibindo {{len .Stations}} de {{.StationsTotal}} postos.</p>{{end}}<ul class="link-list">{{range .Stations}}<li><a href="{{.Href}}">{{.Label}}</a>{{if .Note}} <span class="muted">{{.Note}}</span>{{end}}</li>{{end}}</ul></section>{{end}}
  {{template "modules" .}}
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}. Cálculo Abastevo para resumos e rankings.</p></div>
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
  <h2>Histórico por pesquisa</h2>
  {{if .Histories}}{{range .Histories}}<h3>{{.Fuel}} · {{unitShort .Unit}}</h3><div class="table-wrap"><table>
    <caption>Uma linha por pesquisa; lacunas não são preço zero</caption>
    <thead><tr><th scope="col">Período da pesquisa</th><th scope="col" class="num">Preço</th><th scope="col">Coleta</th><th scope="col">Situação</th></tr></thead>
    <tbody>{{range .Points}}<tr><td>{{.Period}}</td><td class="num">{{brlPtr .Amount}}</td><td>{{if .Collected}}{{.Collected}}{{else}}—{{end}}</td><td>{{if .Missing}}Sem observação nesta pesquisa{{else}}Observação publicada{{end}}</td></tr>{{end}}</tbody>
  </table></div>{{end}}{{else}}<div class="notice"><strong>Sem histórico publicado.</strong><p>Não há observações anteriores para este posto.</p></div>{{end}}
  {{if .OfficialRecords}}<h2>Registros oficiais vinculados</h2><p class="muted">Vínculo de empresa atual na data da decisão; não é histórico de propriedade. Multa não prova adulteração, culpa ou definitividade.</p><ul class="station-list">{{range .OfficialRecords}}<li><a href="/fiscalizacao/registro/{{.RecordID}}/">{{.Status}}</a>{{if .Proceeding}} — {{.Proceeding}}{{end}}{{if .Amount}} · {{.Amount}}{{end}}{{if .DueOn}} · vencimento {{.DueOn}}{{else if .DecidedOn}} · decisão {{.DecidedOn}}{{end}} · {{.AssociationLabel}}</li>{{end}}</ul>{{if .OfficialMore}}<p class="muted">Há {{.OfficialCount}} registros; exibindo os {{len .OfficialRecords}} mais recentes.</p>{{end}}{{end}}
  <div class="source">
    <p>{{template "anpPriceSource"}}. {{if .Source.URL}}<a href="{{.Source.URL}}">Página oficial da pesquisa</a>.{{end}}</p>
    <p class="muted source-url">Revisão: {{if .Source.Period}}{{.Source.Period}}{{else}}não informada{{end}} · checksum: {{if .Source.Checksum}}{{.Source.Checksum}}{{else}}não informado{{end}} · parser: {{if .Source.ParserVersion}}{{.Source.ParserVersion}}{{else}}não informado{{end}} · publicação na fonte: {{if .Source.PublishedAt}}{{.Source.PublishedAt}}{{else}}não informada{{end}}</p>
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
  {{template "summary" .National}}
  {{template "comparison" .Comparison}}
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
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}. Cálculo Abastevo para mínimo, máximo, média da amostra e dispersão.</p></div>
  <div class="links"><a href="/precos/">Preços no Brasil</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "fuelArea"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{.H1}}</h1>
  <p class="lead">{{.Lead}}</p>
  {{if .WeekSummary}}<p class="lead">{{.WeekSummary}}</p>{{end}}
  <h2>Resumo da amostra</h2>
  {{template "summary" .Summary}}
  {{with .Detour}}<p><a class="sample-link" href="{{.Href}}">{{.Label}}</a></p>{{end}}
  {{template "comparison" .Comparison}}
  {{if .Stations}}<h2>Postos com preço nesta pesquisa</h2>
  <p class="muted">{{.StationsTotal}} {{plural .StationsTotal "posto" "postos"}} na amostra.{{if gt .StationsTotal (len .Stations)}} Exibindo {{len .Stations}} de {{.StationsTotal}} postos, pelos menores preços.{{end}}</p>
  <div class="table-wrap"><table>
    <caption>Preços encontrados nesta amostra e período; não é preço ao vivo</caption>
    <thead><tr><th scope="col">#</th><th scope="col">Posto</th><th scope="col" class="num">Preço</th><th scope="col">Bairro</th><th scope="col">Coleta</th><th scope="col">Empates</th></tr></thead>
    <tbody>{{range .Stations}}<tr><td>{{.Position}}</td><td><a href="/postos/{{.StationID}}/">{{.Name}}</a>{{if .LegalName}}<small class="station-legal-name muted">{{.LegalName}}</small>{{end}}</td><td class="num">{{brl .Amount}}</td><td>{{if .District}}{{.District}}{{else}}—{{end}}</td><td>{{.Collected}}</td><td>{{if gt .TieCount 1}}<span class="tag">{{.TieCount}} no mesmo preço</span>{{else}}—{{end}}</td></tr>{{end}}</tbody>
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
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}. Cálculo Abastevo para mínimo, máximo, média da amostra e dispersão.</p></div>
  <div class="links"><a href="/precos/">Preços no Brasil</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "curiosidades"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Perguntas aprovadas sobre os dados</h1>
  <p class="lead">Respostas determinísticas sobre a amostra, os preços e a cobertura da pesquisa mais recente. Não são previsões nem conclusões geradas automaticamente.</p>
  <div class="grid qa-grid">
    {{range .Cards}}<article class="card qa-card"><h2>{{.Question}}</h2><p class="qa-answer">{{.Answer}}</p>{{if .Caveat}}<p class="qa-caveat">{{.Caveat}}</p>{{end}}<p class="qa-meta">{{.Formula}} <a href="{{.SourceHref}}">Método e fonte</a></p></article>{{end}}
  </div>
  <div class="notice"><strong>Impressão e dados abertos</strong><p>Esta página foi preparada para impressão; a navegação e os formulários não aparecem no papel. Os mesmos recortes estão disponíveis em CSV no <a href="{{.DownloadsHref}}">diretório de downloads</a>.</p></div>
  {{template "modules" .}}
  <div class="links"><a href="/dados/">Baixar dados públicos</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "dados"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Baixar dados públicos</h1>
  <p class="lead">CSV e manifesto derivados da pesquisa ANP mais recente. Amostra datada, sem preço ao vivo.</p>
  <p class="synthetic" role="note">Publicação candidata. A redistribuição de preços/cadastro depende de direitos compatíveis e da política de precisão monetária; os arquivos não são publicados por esta geração.</p>
  <h2>Arquivos desta versão</h2>
  <p class="muted">Versão: {{.Release}} · Pesquisa: {{if .Period}}{{.Period}}{{else}}sem pesquisa publicada{{end}}</p>
  <ul class="station-list">
    {{range .Files}}<li><a href="{{.Href}}">{{.Label}}</a> — {{.Rows}} linhas · {{.Bytes}} bytes</li>{{end}}
    <li><a href="{{.Manifest.Href}}">{{.Manifest.Label}}</a> — hashes, contagens e notas</li>
  </ul>
  <h2 id="notas">Notas</h2>
  <ul>{{range .Notes}}<li>{{.}}</li>{{end}}</ul>
  <div class="source"><p>{{template "anpPriceSource"}}. Cálculo e exibição: Abastevo. Não afiliado à ANP. Código sob licença de atribuição visível Abastevo.</p></div>
  {{template "modules" .}}
  <div class="links"><a href="/curiosidades/">Perguntas aprovadas</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "metodologia"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>Metodologia e fontes</h1>
  <p class="lead">Como os preços, resumos e lacunas são construídos — e o que este portal não afirma.</p>
  <div class="doc">
  <section class="doc-section">
    <h2>Fontes</h2>
    <div class="doc-body">
      <ul>
        <li><strong>Cadastro de postos:</strong> dados cadastrais de revendedores da ANP, reutilizados pelo Directory. UUID canônico e CNPJ completo são preservados; um CNPJ inválido não é inventado.</li>
        <li><strong>Preços:</strong> Levantamento de Preços de Combustíveis da ANP, arquivo de posto por semana. Período e data de coleta vêm da fonte.</li>
        <li><strong>Fiscalização e multas:</strong> fatos oficiais separados, ainda não admitidos. Não há score de risco.</li>
      </ul>
    </div>
  </section>
  <section class="doc-section">
    <h2>Datas e relógios</h2>
    <div class="doc-body">
      <ul>
        <li><strong>Coleta:</strong> data em que a ANP coletou o preço.</li>
        <li><strong>Pesquisa:</strong> semana de referência (início e fim).</li>
        <li><strong>Publicação Abastevo:</strong> quando o arquivo estático foi gerado.</li>
        <li><strong>Última verificação da fonte:</strong> separada da publicação; uma geração nova não rejuvenece a fonte.</li>
      </ul>
      <p>Um preço é sempre “encontrado na pesquisa de [período]”. Não é preço ao vivo e não garante disponibilidade atual.</p>
    </div>
  </section>
  <section class="doc-section">
    <h2>Amostra e rankings</h2>
    <div class="doc-body">
      <ul>
        <li>A pesquisa é amostral; não cobre todos os postos nem todos os dias.</li>
        <li>Rankings são “menores preços encontrados nesta amostra e período”, com contagem de postos, empates e exclusões.</li>
        <li>Um município só recebe ranking com pelo menos 5 postos com observação; abaixo disso, mostramos amostra insuficiente.</li>
        <li>Semana ausente é lacuna, nunca preço zero. Um mínimo histórico não é uma oferta atual.</li>
      </ul>
    </div>
  </section>
  <section class="doc-section" id="media-da-amostra">
    <h2>Média da amostra e comparação entre pesquisas</h2>
    <div class="doc-body">
      <p>A média da amostra é a média simples do preço mais recente de cada posto da amostra, em cada combustível e recorte. Só aparece quando a amostra tem pelo menos 5 postos. É um cálculo do abastevo a partir dos dados da ANP, e não uma estatística oficial da agência. A variação entre duas pesquisas só é calculada quando os postos da amostra são os mesmos; quando a amostra muda, mostramos os números das duas pesquisas lado a lado, sem variação.</p>
    </div>
  </section>
  <section class="doc-section">
    <h2>Dados oficiais e cálculos Abastevo</h2>
    <div class="doc-body">
      <p>“Fonte: ANP” identifica o fato oficial. “Cálculo Abastevo” identifica mínimo, máximo, dispersão, médias e rankings derivados. Um resumo derivado não é uma estatística oficial da ANP e não é calculado pela média das médias municipais.</p>
    </div>
  </section>
  <section class="doc-section">
    <h2>Correções e retiradas</h2>
    <div class="doc-body">
      <p>Uma correção da fonte gera uma nova revisão; páginas, resumos e índices são reconstruídos a partir dela. Registros retirados não voltam por rollback. O portal não promete apagar cópias já baixadas por terceiros.</p>
    </div>
  </section>
  <section class="doc-section">
    <h2>Privacidade e independência</h2>
    <div class="doc-body">
      <p>Nenhuma consulta chama a API do Abastevo, a API da ANP ou o banco. O navegador baixa apenas arquivos estáticos públicos. Não publicamos CPF, fotos de usuários, GPS de colaboradores, documentos internos ou dados de conta. Pagamento ou patrocínio não altera a ordem dos preços nem os fatos oficiais.</p>
    </div>
  </section>
  <section class="doc-section">
    <h2>Bloqueios atuais</h2>
    <div class="doc-body">
      <ul>
        <li>A publicação pública de preços reais depende de direitos compatíveis e de uma política registrada de precisão monetária para preços com mais de três casas decimais.</li>
        <li>A fiscalização depende da aceitação do fluxo oficial e da associação segura ao posto; até lá, a página explica a ausência e não inventa registros.</li>
      </ul>
    </div>
  </section>
  </div>
  <div class="source">
    <p>{{template "anpPriceSource"}}. Cálculo e exibição: Abastevo. Não afiliado à ANP. Código sob licença de atribuição visível Abastevo.</p>
    <p class="muted source-url">Snapshot: {{.InputHash}} · versão dos cálculos: abastevo-metrics-v1 · publicação: {{if .PublishedAt}}{{.PublishedAt}}{{else}}não publicada{{end}}</p>
  </div>
  {{template "modules" .}}
</main>
{{template "foot" .}}{{end}}

{{define "fiscalizacao"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  {{if .HasData}}
  <h1>{{.Title}}</h1>
  <p class="lead">Multas aplicadas, event-level, da edição {{.Manifest.Edition}} ({{.Manifest.SourcePeriod}}). Não é score de risco, não prova adulteração e não declara culpa ou definitividade.</p>
  <div class="grid summary-grid">
    <section class="card"><h2>Total</h2><p class="price">{{.Total}}</p><p class="muted">registros oficiais nesta edição</p></section>
    <section class="card"><h2>Vinculados</h2><p class="price">{{.Linked}}</p><p class="muted">com posto atual na data da decisão</p></section>
    <section class="card"><h2>Sem vínculo</h2><p class="price">{{.Unmatched}}</p><p class="muted">unmatched, wrong branch ou succession review; nenhum posto exibido</p></section>
    <section class="card"><h2>Ambíguos</h2><p class="price">{{.Ambiguous}}</p><p class="muted">mais de um posto possível; nenhum posto exibido</p></section>
  </div>
  <div class="notice"><strong>Como ler um registro oficial</strong><p>O status é o texto da fonte. Uma multa ou ação não prova adulteração, interdição atual ou culpa definitiva. Ausência de registro não é certidão negativa. A data de vencimento não é a data da ocorrência nem prova de propriedade. O vínculo é a decisão de empresa atual na data indicada, não um histórico de propriedade.</p></div>
  <div class="source"><p>{{template "anpFinesSource"}}. Edição {{.Manifest.Edition}} · período {{.Manifest.SourcePeriod}} · clock {{.Manifest.SourceClockValue}} ({{.Manifest.SourceClockPrecision}}).</p><details><summary>Detalhes da publicação</summary><p class="muted source-url">Revisão {{.Manifest.RevisionID}} · lease {{.Manifest.LeaseID}} · checksum {{.Manifest.SourceChecksum}} · política {{.Manifest.AssociationPolicy}}/{{.Manifest.AssociationScope}} · decisão {{.Manifest.AssociationDecisionDay}}.</p></details></div>
  {{if and .SearchRelease (eq .Page 1)}}<section class="explorer" data-portal-fiscal data-shard-base="/dados/busca/" data-release="{{.SearchRelease}}" aria-labelledby="buscar-registros">
    <h2 id="buscar-registros">Multas na sua cidade</h2>
    <p class="muted">Selecione seu estado e sua cidade para consultar os registros desta edição. Você também pode buscar pelo nome fantasia, razão social ou CNPJ.</p>
    <div class="fiscal-filters">
      <div><label for="fiscal-state">Estado</label><select id="fiscal-state" data-fiscal-state disabled><option value="">Carregando estados…</option></select></div>
      <div><label for="fiscal-city">Cidade</label><select id="fiscal-city" data-fiscal-city disabled><option value="">Selecione um estado primeiro</option></select></div>
      <button class="button button-secondary" type="button" data-fiscal-clear>Limpar filtros</button>
    </div>
    <div class="finder"><label for="fiscal-q">Posto, CNPJ, cidade ou estado</label><input id="fiscal-q" data-finder-input type="search" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="fiscal-suggestions" placeholder="Ex.: 04.218.406/0001-04, Cuiabá ou Bahia"><ul id="fiscal-suggestions" class="suggestions" role="listbox" aria-label="Sugestões" data-finder-suggestions hidden></ul></div>
    <div class="scope-chip" data-finder-scope hidden></div>
    <p class="muted" data-fiscal-status role="status" aria-live="polite">A busca interativa requer JavaScript; a lista paginada abaixo funciona sem ela.</p>
    <ul class="station-list" data-fiscal-results aria-label="Registros encontrados"></ul>
    <button class="button" type="button" data-fiscal-more hidden>Mostrar mais registros</button>
  </section>{{end}}
  <section data-fiscal-directory>
  <h2>Registros{{if gt .Pages 1}} — página {{.Page}} de {{.Pages}}{{end}}</h2>
  {{if .Records}}<div class="table-wrap"><table>
    <caption>Multas aplicadas; uma linha por evento; vínculo de posto apenas quando decidido com segurança</caption>
    <thead><tr><th scope="col">CNPJ</th><th scope="col">Status</th><th scope="col">Processo</th><th scope="col" class="num">Valor</th><th scope="col">Vencimento</th><th scope="col">Decisão</th><th scope="col">Vínculo</th><th scope="col">Detalhe</th></tr></thead>
    <tbody>{{range .Records}}<tr>
      <td>{{.CNPJ}}</td><td>{{.Status}}</td><td>{{if .Proceeding}}{{.Proceeding}}{{else}}—{{end}}</td>
      <td class="num">{{if .Amount}}{{.Amount}}{{else}}—{{end}}</td>
      <td>{{if .DueOn}}{{.DueOn}}{{else}}—{{end}}</td>
      <td>{{if .DecidedOn}}{{.DecidedOn}}{{else}}{{if .AsOf}}{{.AsOf}}{{else}}—{{end}}{{end}}</td>
      <td>{{if .StationHref}}<a href="{{.StationHref}}">{{.StationName}}</a>{{if .StationLegalName}}<small class="station-legal-name muted">{{.StationLegalName}}</small>{{end}}{{else}}{{.AssociationLabel}}{{end}}</td>
      <td><a href="/fiscalizacao/registro/{{.RecordID}}/">Abrir</a></td>
    </tr>{{end}}</tbody>
  </table></div>{{else}}<div class="notice"><strong>Sem registros oficiais nesta edição.</strong></div>{{end}}
  <div class="links">{{if .PrevHref}}<a href="{{.PrevHref}}">Página anterior</a>{{end}}{{if .NextHref}}<a href="{{.NextHref}}">Próxima página</a>{{end}}<a href="/metodologia/">Metodologia e fontes</a>{{if .OfficialOnly}}{{else}}<a href="/consultar/">Consultar preços</a>{{end}}</div>
  </section>
  {{template "modules" .}}
  {{else}}
  <h1>Fiscalização — ainda não disponível</h1>
  <p class="lead">Este recorte depende da aceitação do fluxo oficial de fiscalização e da associação segura ao posto. Até lá, nenhum registro é exibido.</p>
  <div class="notice"><strong>Por que a página está vazia</strong><p>O adaptador oficial existe como contrato local, mas o fluxo ao vivo, a cobertura completa e a associação segura ao posto ainda não foram aceitos. Publicar uma lista parcial ou inventar registros seria pior do que dizer “ainda não disponível”.</p></div>
  <h2>O que será exibido quando o recorte for aceito</h2>
  <ul>
    <li>Tipo e status exatamente como informados pela fonte (ação, auto, processo, multa ou decisão), com data e precisão de extração.</li>
    <li>Referência ao documento e ao período, além do escopo da empresa atual versus histórico comprovado do estabelecimento.</li>
    <li>Aviso de que uma multa ou ação não prova adulteração, interdição atual ou culpa definitiva; ausência de registro não é certidão negativa.</li>
    <li>Nenhum CPF, documento interno, foto de usuário ou score de risco.</li>
  </ul>
  <p>A indisponibilidade deste recorte não desabilita a consulta de preços, o resumo regional ou a metodologia.</p>
  <div class="links">{{if .OfficialOnly}}<a href="/fiscalizacao/">Fiscalização</a>{{else}}<a href="/consultar/">Consultar preços</a>{{end}}<a href="/metodologia/">Metodologia e fontes</a></div>
  {{end}}
</main>
{{template "foot" .}}{{end}}

{{define "fiscalizacaoRecord"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <h1>{{.Record.Status}}</h1>
  <p class="lead">CNPJ {{.Record.CNPJ}} · {{.Record.AssociationLabel}}</p>
  <div class="grid summary-grid">
    <section class="card"><h2>Vínculo</h2>{{if .Record.StationHref}}<p><a href="{{.Record.StationHref}}">{{.Record.StationName}}</a>{{if .Record.StationLegalName}}<small class="station-legal-name muted">{{.Record.StationLegalName}}</small>{{end}}</p>{{else}}<p>{{.Record.AssociationLabel}}.</p>{{end}}<p class="muted">{{.Record.AssociationReason}}</p><p class="muted">Vínculo de empresa atual na data da decisão; não é histórico de propriedade.</p></section>
    <section class="card"><h2>Fonte e datas</h2><p>Edição {{.Manifest.Edition}} · período {{.Manifest.SourcePeriod}}</p><p>Extração: {{if .Record.ExtractionMonth}}{{.Record.ExtractionMonth}}{{else}}não informada{{end}}</p><p>Publicação Abastevo: {{.PublishedAt}}</p><p class="muted">Fonte: ANP — multas aplicadas.</p></section>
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
  <div class="source"><p>{{template "anpFinesSource"}}. {{if .Record.SourceURL}}<a href="{{.Record.SourceURL}}">Página oficial da fonte</a>.{{end}}</p><p class="muted source-url">Revisão {{.Record.RevisionID}} · lease {{.Record.LeaseID}} · checksum {{.Record.SourceChecksum}} · publicação {{.Manifest.PublishedAt}}.</p></div>
  <div class="links"><a href="/fiscalizacao/">Voltar à fiscalização</a><a href="/metodologia/">Metodologia e fontes</a>{{if .OfficialOnly}}{{else}}<a href="/consultar/">Consultar preços</a>{{end}}</div>
</main>
{{template "foot" .}}{{end}}

{{define "forumList"}}<ul class="station-list forum-list">{{range .}}<li><a href="{{.Route}}">{{.Title}}</a> <span class="muted">{{.CategoryName}} · {{.Day}}</span>{{if .Excerpt}}<br><span class="muted">{{.Excerpt}}</span>{{end}}</li>{{end}}</ul>{{end}}

{{define "forumHub"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <p class="eyebrow">Equipe abastevo</p>
  <h1>Fórum abastevo</h1>
  <p class="lead">Publicações editoriais da Equipe abastevo sobre combustíveis, mobilidade e os dados do portal, com data e categoria. Os preços continuam nas páginas de cada cidade, sempre com fonte e data da pesquisa ANP.</p>
  <h2>Publicações recentes</h2>
  {{template "forumList" .Posts}}
  {{if gt .Total (len .Posts)}}<p class="muted">Exibindo as {{len .Posts}} publicações mais recentes de {{.Total}}; as demais estão nas categorias.</p>{{end}}
  <h2>Categorias</h2>
  <ul class="station-list">{{range .Categories}}<li><a href="{{.Route}}">{{.Name}}</a> <span class="muted">{{.Count}} {{plural .Count "publicação" "publicações"}}</span></li>{{end}}</ul>
  {{if .AppHref}}<p><a href="{{.AppHref}}">Acompanhe o fórum e os preços no aplicativo abastevo</a></p>{{end}}
  {{template "modules" .}}
  <div class="links"><a href="/precos/">Preços por região</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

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
<main id="conteudo" class="wrap">
  <article class="forum-post">
    <p class="eyebrow"><a href="{{.CategoryHref}}">{{.CategoryName}}</a></p>
    <h1>{{.PostTitle}}</h1>
    <p class="post-meta muted">Por {{if .AboutHref}}<a href="{{.AboutHref}}">{{.Author}}</a>{{else}}{{.Author}}{{end}} · Publicado em <time datetime="{{.PublishedISO}}">{{.PublishedDay}}</time>{{if .ShowUpdated}} · Atualizado em <time datetime="{{.UpdatedISO}}">{{.UpdatedDay}}</time>{{end}}</p>
    {{if .Related}}<ul class="chips" aria-label="Dados relacionados">{{range .Related}}<li><a class="tag" href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul>{{end}}
    <div class="post-body">{{range .Blocks}}{{if eq .Kind "heading"}}
      <h2>{{.Text}}</h2>{{else if eq .Kind "bullets"}}
      <ul>{{range .Items}}<li>{{.}}</li>{{end}}</ul>{{else}}
      <p>{{range $i, $line := .Lines}}{{if $i}}<br>{{end}}{{$line}}{{end}}</p>{{end}}{{end}}
    </div>
  </article>
  <div class="source"><p><strong>Fonte:</strong> {{.Author}}, publicação editorial do fórum abastevo. Texto datado; não é preço ao vivo nem estatística oficial da ANP.</p></div>
  {{if .AppHref}}<p><a href="{{.AppHref}}">Acompanhe o fórum e os preços no aplicativo abastevo</a></p>{{end}}
  {{template "modules" .}}
  <div class="links"><a href="/forum/">Todas as publicações do fórum</a><a href="{{.CategoryHref}}">Mais em {{.CategoryName}}</a><a href="/precos/">Preços por região</a></div>
</main>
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
