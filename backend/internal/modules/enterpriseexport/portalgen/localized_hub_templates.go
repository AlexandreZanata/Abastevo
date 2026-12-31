package portalgen

// localizedHubTemplates is the English and Spanish rendering of the six
// portal sections; it mirrors hubTemplates with catalog strings.
const localizedHubTemplates = `
{{define "localizedHub"}}{{if eq .Hub "consultar"}}{{template "localizedConsult" .}}{{else if eq .Hub "precos"}}{{template "localizedPrices" .}}{{else if eq .Hub "fiscalizacao"}}{{template "localizedFines" .}}{{else if eq .Hub "curiosidades"}}{{template "localizedInsights" .}}{{else if eq .Hub "forum"}}{{template "localizedForumHub" .}}{{else}}{{template "localizedDoc" .}}{{end}}{{end}}

{{define "localizedSummary"}}{{$locale := .Locale}}{{if .Summary}}<div class="table-wrap data-table table-stack">
  <table>
    <caption>{{msg $locale "section.summary"}} · {{.Period}}</caption>
    <thead><tr><th scope="col">{{msg $locale "col.fuel"}}</th><th scope="col" class="num">{{msg $locale "col.stations"}}</th><th scope="col" class="num">{{msg $locale "hub.col.min"}}</th><th scope="col" class="num">{{msg $locale "hub.col.mean"}}</th><th scope="col" class="num">{{msg $locale "hub.col.max"}}</th><th scope="col" class="go"><span class="search-label">{{msg $locale "hub.open"}}</span></th></tr></thead>
    <tbody>{{range .Summary}}<tr{{if .Href}} data-href="{{.Href}}"{{end}}>
      <td data-label="{{msg $locale "col.fuel"}}">{{if .Href}}<a class="row-title" href="{{.Href}}">{{.Fuel}}</a>{{else}}<span class="row-title">{{.Fuel}}</span>{{end}}{{if .Unit}} <span class="unit">{{.Unit}}</span>{{end}}{{if .Small}} <span class="tag tag-warn">{{msg $locale "sample.small"}}</span>{{end}}</td>
      <td class="num" data-label="{{msg $locale "col.stations"}}">{{.Stations}}</td>
      <td class="num" data-label="{{msg $locale "hub.col.min"}}">{{.Min}}</td>
      <td class="num mean" data-label="{{msg $locale "hub.col.mean"}}">{{.Mean}}</td>
      <td class="num" data-label="{{msg $locale "hub.col.max"}}">{{.Max}}</td>
      <td class="go">{{if .Href}}<a href="{{.Href}}" tabindex="-1" aria-hidden="true"><span class="ico ico-arrow"></span></a>{{end}}</td>
    </tr>{{end}}</tbody>
  </table>
</div>
{{range .Detail}}<details class="more-detail"><summary>{{msg $locale "hub.more"}}</summary>{{template "localizedTable" .}}</details>{{end}}{{end}}{{end}}

{{define "localizedConsult"}}{{$locale := .Locale}}{{$route := .Route}}
  <div class="page-head"><div><h1>{{msg $locale "hub.search.title"}}</h1><p>{{msg $locale "hub.search.lead"}}</p></div></div>
  {{with .Search}}<form class="finder-form" data-portal-finder data-shard-base="/dados/busca/" data-release="{{.Release}}" data-locale="{{$locale.Code}}" data-portal-copy="{{.Copy}}" data-station-prefix="{{.StationPrefix}}" action="{{$route}}" method="get" role="search">
    <label class="search-label" for="portal-q">{{msg $locale "search.input"}}</label>
    <div class="finder search-box">
      <span class="ico ico-search" aria-hidden="true"></span>
      <input id="portal-q" name="q" data-finder-input type="search" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="portal-suggestions" placeholder="{{msg $locale "search.example"}}">
      <button class="search-clear" type="button" data-finder-clear aria-label="{{msg $locale "hub.search.clear"}}" hidden><span class="ico ico-close" aria-hidden="true"></span></button>
      <button class="button" type="submit">{{msg $locale "nav.search"}}</button>
      <ul id="portal-suggestions" class="suggestions" role="listbox" aria-label="{{msg $locale "explorer.suggestions"}}" data-finder-suggestions hidden></ul>
    </div>
    <p class="survey-line"><span><span class="ico ico-calendar" aria-hidden="true"></span>{{msg $locale "period.label"}} · {{$.Period}}</span><span>{{msg $locale "hub.search.note"}}</span></p>
    <div class="scope-chip" data-finder-scope hidden></div>
    <p class="muted" data-address-hint hidden>{{msg $locale "hub.search.addressHint"}}</p>
    <div data-address-controls hidden>
      <p><label for="portal-address">{{msg $locale "hub.search.addressLabel"}}</label>
        <input id="portal-address" data-address-input type="search" maxlength="80" autocomplete="off" spellcheck="false" aria-describedby="address-privacy" placeholder="{{msg $locale "hub.search.addressExample"}}"></p>
      <p id="address-privacy" class="muted">{{msg $locale "hub.search.addressPrivacy"}}</p>
      <button type="button" class="link-button" data-address-suggest hidden></button>
    </div>
    <div class="section-head results-head" data-finder-head hidden>
      <h2><span data-finder-title></span><span class="count" data-finder-count></span></h2>
      <div class="results-controls">
        <select data-finder-fuel aria-label="{{msg $locale "col.fuel"}}">{{range .Fuels}}<option value="{{.Code}}">{{.Label}}</option>{{end}}</select>
        <select data-finder-order aria-label="{{msg $locale "explorer.order"}}"><option value="asc">{{msg $locale "hub.order.asc"}}</option><option value="desc">{{msg $locale "hub.order.desc"}}</option><option value="name">{{msg $locale "hub.order.name"}}</option></select>
      </div>
    </div>
    <p data-finder-status role="status" aria-live="polite"></p>
    <ul class="rows station-list station-results" data-finder-results aria-label="{{msg $locale "search.results"}}"></ul>
    <button class="show-all" type="button" data-finder-all hidden></button>
  </form>
  <noscript><p class="muted">{{msg $locale "search.noJS"}}</p></noscript>
  <h2>{{msg $locale "search.states"}}</h2>
  {{if .States}}<ul class="rows rows-columns">{{range .States}}<li><a href="{{.Href}}">{{.Label}}</a><span class="row-meta">{{.Note}}</span></li>{{end}}</ul>
  {{else}}<p class="notice">{{msg $locale "price.empty"}}</p>{{end}}{{end}}
  {{if .Summary}}<h2>{{msg $locale "search.national"}}</h2>{{template "localizedSummary" .}}{{end}}
{{end}}

{{define "localizedPrices"}}{{$locale := .Locale}}
  <div class="page-head"><div><h1>{{msg $locale "hub.prices.title"}}</h1>{{if .Answer}}<p class="lead" data-answer>{{.Answer}}</p>{{else}}<p>{{msg $locale "hub.prices.lead"}}</p>{{end}}</div></div>
  <div class="head-controls">
    <div class="head-filters">
      {{if .Regions}}<details class="picker" name="hub-picker"><summary><span class="ico ico-pin" aria-hidden="true"></span><span class="search-label">{{msg $locale "hub.region"}}: </span>{{msg $locale "data.country"}}</summary><ul><li><a href="{{.Route}}" aria-current="page">{{msg $locale "data.country"}}</a></li>{{range .Regions}}<li><a href="{{.Href}}">{{.Label}}{{if .Note}} <small>({{.Note}})</small>{{end}}</a></li>{{end}}</ul></details>{{end}}
      <p class="chip"><span class="ico ico-calendar" aria-hidden="true"></span><span class="search-label">{{msg $locale "period.label"}}: </span>{{.Period}}</p>
    </div>
    <a class="quiet-link" href="{{.MethodHref}}#media-da-amostra">{{msg $locale "hub.prices.method"}}</a>
  </div>
  <h2>{{msg $locale "search.national"}}</h2>
  {{if .NoPrices}}<p class="notice">{{msg $locale "price.empty"}}</p>{{end}}
  {{template "localizedSummary" .}}
  <p class="note-inline"><span class="ico ico-info" aria-hidden="true"></span><span>{{msg $locale "hub.prices.note"}}</span></p>
  <p class="arrow-row">{{if .Explorer}}<a class="arrow-link" href="#explorar-precos">{{msg $locale "hub.prices.stations"}} <span class="ico ico-arrow" aria-hidden="true"></span></a>{{end}}{{if .Regions}}<a class="arrow-link" href="#estados">{{msg $locale "hub.prices.states"}} <span class="ico ico-arrow" aria-hidden="true"></span></a>{{end}}</p>
  {{if .Explorer}}{{template "localizedExplorer" .}}{{end}}
  {{if .Regions}}<h2 id="estados">{{msg $locale "section.states"}}</h2>
  <ul class="rows rows-columns">{{range .Regions}}<li><a href="{{.Href}}">{{.Label}}</a><span class="row-meta">{{.Note}}</span></li>{{end}}</ul>{{end}}
  {{range .Tables}}{{template "localizedTable" .}}{{end}}
  {{if or .Rankings .NoRanking}}<section id="portal-rankings">
    <h2>{{msg $locale "section.rankings"}}</h2>
    {{if .NoRanking}}<p class="notice">{{.NoRanking}}</p>{{else}}<p>{{msg $locale "ranking.warning"}}</p>{{range .Rankings}}{{template "localizedTable" .}}{{end}}{{end}}
  </section>{{end}}
  <div class="source"><p><strong>{{msg $locale "source"}}</strong> <a href="https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/serie-historica-de-precos-de-combustiveis">{{msg $locale "agency"}}</a>. {{msg $locale "price.note"}}</p>{{template "localizedUpdated" .}}</div>
{{end}}

{{define "localizedFines"}}{{$locale := .Locale}}{{with .Enforcement}}
  <div class="page-head ruled">
    <div><h1>{{msg $locale "hub.fiscal.title"}}</h1><p>{{msg $locale "hub.fiscal.lead"}}</p></div>
    {{if .EditionShort}}<p class="chip page-head-aside"><span class="ico ico-calendar" aria-hidden="true"></span>{{.EditionShort}}</p>{{end}}
  </div>
  {{if .HasData}}
  <dl class="stat-strip">{{range .Stats}}
    <div><dt>{{.Label}}</dt><dd>{{.Count}}</dd>{{if .Detail}}<dd class="stat-detail">{{.Detail}}</dd>{{end}}</div>{{end}}
  </dl>
  {{if .Release}}<section class="explorer" data-portal-fiscal data-shard-base="/dados/busca/" data-release="{{.Release}}" data-locale="{{$locale.Code}}" data-portal-copy="{{.Copy}}" data-record-prefix="{{.RecordPrefix}}" aria-labelledby="buscar-registros">
    <div class="section-head"><h2 id="buscar-registros">{{msg $locale "hub.fiscal.search"}}</h2><button class="quiet-link" type="button" data-fiscal-clear>{{msg $locale "fiscal.search.clear"}}</button></div>
    <form class="fiscal-search" data-fiscal-form role="search">
      <div class="finder"><label for="fiscal-q">{{msg $locale "hub.fiscal.query"}}</label><span class="field-icon"><span class="ico ico-search" aria-hidden="true"></span><input id="fiscal-q" data-finder-input type="search" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="fiscal-suggestions" placeholder="{{msg $locale "hub.fiscal.queryExample"}}"></span><ul id="fiscal-suggestions" class="suggestions" role="listbox" aria-label="{{msg $locale "explorer.suggestions"}}" data-finder-suggestions hidden></ul></div>
      <div><label for="fiscal-state">{{msg $locale "explorer.state"}}</label><select id="fiscal-state" data-fiscal-state disabled><option value="">{{msg $locale "fiscal.search.loadingStates"}}</option></select></div>
      <div><label for="fiscal-city">{{msg $locale "explorer.city"}}</label><select id="fiscal-city" data-fiscal-city disabled><option value="">{{msg $locale "fiscal.runtime.selectState"}}</option></select></div>
      <button class="button" type="submit">{{msg $locale "nav.search"}}</button>
    </form>
    <div class="scope-chip" data-finder-scope hidden></div>
    <p class="muted" data-fiscal-status role="status" aria-live="polite">{{msg $locale "fiscal.search.noJS"}}</p>
    <ul class="rows station-list fiscal-results" data-fiscal-results aria-label="{{msg $locale "fiscal.search.results"}}"></ul>
    <button class="button button-secondary" type="button" data-fiscal-more hidden>{{msg $locale "fiscal.search.more"}}</button>
  </section>{{end}}
  <div class="note"><span class="ico ico-info" aria-hidden="true"></span><div>
    <strong>{{msg $locale "hub.fiscal.read"}}</strong>
    <p>{{msg $locale "hub.fiscal.appeal"}}</p>
    <details><summary>{{msg $locale "hub.fiscal.limits"}}</summary><p>{{.Lead}}</p><p>{{msg $locale "fiscal.limits"}}</p></details>
    <a class="arrow-link" href="https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos" target="_blank" rel="noopener">{{msg $locale "hub.fiscal.source"}} <span class="ico ico-external" aria-hidden="true"></span></a>
  </div></div>
  <section data-fiscal-directory>
    <h2>{{.DirectoryTitle}}</h2>
    {{if .Records.Rows}}<div class="table-wrap data-table table-stack"><table><caption>{{.Records.Title}}</caption>
      <thead><tr>{{range .Records.Headers}}<th scope="col">{{.}}</th>{{end}}</tr></thead>
      <tbody>{{range .Cards}}<tr>{{range .}}<td data-label="{{.Label}}">{{if .Href}}<a href="{{.Href}}">{{.Text}}</a>{{else}}{{.Text}}{{end}}{{range .Details}}<small class="station-legal-name muted">{{.}}</small>{{end}}</td>{{end}}</tr>{{end}}</tbody>
    </table></div>{{else}}<p class="notice">{{msg $locale "fiscal.directory.empty"}}</p>{{end}}
    <p class="arrow-row">{{if .PrevHref}}<a class="arrow-link" href="{{.PrevHref}}">{{msg $locale "fiscal.previous"}}</a>{{end}}{{if .NextHref}}<a class="arrow-link" href="{{.NextHref}}">{{msg $locale "fiscal.next"}} <span class="ico ico-arrow" aria-hidden="true"></span></a>{{end}}</p>
  </section>
  <div class="source">
    <p>{{template "localizedFinesSource" $locale}}. {{.Edition}}.</p>
    <details><summary>{{msg $locale "section.publication"}}</summary><p class="muted source-url">{{.Publication}}</p></details>
  </div>
  {{else}}
  <div class="note"><span class="ico ico-info" aria-hidden="true"></span><div><strong>{{msg $locale "fiscal.unavailable.title"}}</strong><p>{{msg $locale "fiscal.unavailable.body"}}</p></div></div>
  <h2>{{msg $locale "fiscal.unavailable.heading"}}</h2>
  <ul>
    <li>{{msg $locale "fiscal.unavailable.fields"}}</li>
    <li>{{msg $locale "fiscal.unavailable.company"}}</li>
    <li>{{msg $locale "fiscal.unavailable.caveat"}}</li>
    <li>{{msg $locale "fiscal.unavailable.privacy"}}</li>
  </ul>
  <p>{{msg $locale "fiscal.unavailable.related"}}</p>
  {{end}}{{end}}
{{end}}

{{define "localizedInsights"}}{{$locale := .Locale}}
  <div class="page-head ruled">
    <div><h1>{{msg $locale "hub.insights.title"}}</h1><p>{{msg $locale "hub.insights.lead"}}</p></div>
    <p class="chip page-head-aside"><span class="ico ico-calendar" aria-hidden="true"></span><span class="search-label">{{msg $locale "period.label"}}: </span>{{.Period}}</p>
  </div>
  <div class="split split-40">
    {{with .Featured}}<section class="feature-card">
      <h2>{{.Title}}</h2>
      {{if .Figure}}<p class="figure"><strong>{{.Figure}}</strong> <span>{{.FigureUnit}}</span></p>{{end}}
      <p>{{if .Summary}}{{.Summary}}{{else}}{{.Body}}{{end}}</p>
      {{if .Detail}}<p class="feature-caveat">{{.Detail}}</p>{{end}}
      {{if .Summary}}<details><summary>{{msg $locale "hub.insights.count"}}</summary><p>{{.Body}}</p></details>{{end}}
      <a class="arrow-link" href="{{.SourceHref}}">{{msg $locale "hub.insights.how"}} <span class="ico ico-arrow" aria-hidden="true"></span></a>
    </section>{{end}}
    {{if .Others}}<section aria-labelledby="outras-perguntas">
      <h2 id="outras-perguntas">{{msg $locale "hub.insights.others"}}</h2>
      <div class="faq-list">{{range $i, $n := .Others}}<details{{if eq $i 0}} open{{end}}{{if $n.ID}} id="{{$n.ID}}"{{end}}><summary>{{$n.Title}}</summary><div class="faq-body"><p>{{$n.Body}}</p>{{if $n.Detail}}<p class="qa-meta">{{$n.Detail}}</p>{{end}}{{if $n.SourceHref}}<p class="qa-meta"><a href="{{$n.SourceHref}}">{{msg $locale "source.link"}}</a></p>{{end}}</div></details>{{end}}</div>
    </section>{{end}}
  </div>
  {{range .Tables}}{{template "localizedTable" .}}{{end}}
  <div class="page-foot"><p>{{msg $locale "insights.caveat"}}</p></div>
{{end}}

{{define "localizedForumHub"}}{{$locale := .Locale}}{{with .Forum}}
  <div data-portal-forum data-forum-total="{{.Total}}" data-forum-none="{{msg $locale "hub.forum.none"}}">
  <div class="page-head ruled">
    <div><h1>{{.Brand}}</h1><p>{{msg $locale "hub.forum.lead"}}</p></div>
    <div class="forum-search" role="search" data-forum-search hidden><span class="ico ico-search" aria-hidden="true"></span><input type="search" data-forum-query maxlength="80" autocomplete="off" aria-label="{{msg $locale "hub.forum.search"}}" placeholder="{{msg $locale "hub.forum.search"}}"></div>
  </div>
  <p class="forum-results-status" data-forum-status role="status" aria-live="polite"></p>
  <ul class="rows post-rows" data-forum-results aria-label="{{msg $locale "search.results"}}" hidden></ul>
  <div class="forum-hub" data-forum-browse>
    <div class="split split-55">
      {{with .Featured}}<article class="feature-post" data-forum-item>
        {{template "forumMedia" .}}
        <p class="post-meta">{{.Category}} · {{.Date}}{{if eq .Language "pt-BR"}} · {{msg $locale "language.portuguese"}}{{end}}</p>
        <h2><a href="{{.Route}}" lang="{{.Language}}">{{.Title}}</a></h2>
        {{if .Excerpt}}<p lang="{{.Language}}">{{.Excerpt}}</p>{{end}}
        <span class="arrow-link" aria-hidden="true">{{msg $locale "hub.forum.read"}} <span class="ico ico-arrow"></span></span>
      </article>{{end}}
      {{if .More}}<section aria-labelledby="mais-publicacoes">
        <h2 id="mais-publicacoes">{{msg $locale "hub.forum.more"}}</h2>
        <ul class="rows post-rows">{{range .More}}<li data-forum-item><a href="{{.Route}}" lang="{{.Language}}">{{.Title}}</a><span class="row-meta">{{.Category}} · {{.Date}}{{if eq .Language "pt-BR"}} · {{msg $locale "language.portuguese"}}{{end}}</span></li>{{end}}</ul>
      </section>{{end}}
    </div>
    {{if .Rest}}<h2>{{msg $locale "hub.forum.earlier"}}</h2>
    <ul class="rows post-rows rows-columns">{{range .Rest}}<li data-forum-item><a href="{{.Route}}" lang="{{.Language}}">{{.Title}}</a><span class="row-meta">{{.Category}} · {{.Date}}</span></li>{{end}}</ul>{{end}}
    {{if .Limit}}<p class="muted">{{.Limit}}</p>{{end}}
    {{if .Categories}}<h2>{{msg $locale "forum.categories"}}</h2><ul class="rows rows-columns">{{range .Categories}}<li><a data-forum-category href="{{.Href}}">{{.Label}}</a><span class="row-meta">{{.Note}}</span></li>{{end}}</ul>{{end}}
  </div>
  </div>
  {{if .AppHref}}<p><a class="arrow-link" href="{{.AppHref}}">{{msg $locale "forum.app"}} <span class="ico ico-arrow" aria-hidden="true"></span></a></p>{{end}}
  <div class="source"><p>{{msg $locale "forum.lead"}}</p></div>{{end}}
{{end}}

{{define "localizedDoc"}}{{$locale := .Locale}}{{with .Doc}}
  <div class="page-head ruled"><div><h1>{{msg $locale "hub.method.title"}}</h1><p>{{msg $locale "hub.method.lead"}}</p></div></div>
  <div class="doc-layout">
    {{template "docIndex" .Index}}
    <div class="doc-content">{{range .Sections}}
      <section id="{{.ID}}">
        <h2>{{.Title}}</h2>{{range .Blocks}}
        <div class="doc-block">{{if .Title}}<h3>{{.Title}}</h3>{{end}}<p>{{.Body}}</p></div>{{end}}
        {{with .Note}}<div class="note"><span class="ico ico-calendar" aria-hidden="true"></span><div><strong>{{.Title}}</strong><p>{{.Body}}</p></div></div>{{end}}
      </section>{{end}}
    </div>
  </div>
  <div class="source">
    <p><strong>{{msg $locale "source"}}</strong> <a href="https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/serie-historica-de-precos-de-combustiveis">{{msg $locale "agency"}}</a></p>
    <p class="muted source-url">{{.Publication}}</p>
  </div>{{end}}
{{end}}
`
