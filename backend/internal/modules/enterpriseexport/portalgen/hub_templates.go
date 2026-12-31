package portalgen

// hubTemplates renders the six portal sections in Portuguese: Consultar,
// Preços, Fiscalização, Curiosidades, Fórum and Metodologia. They share the
// page opening, fields, divider lists and tables styled under body.hub.
const hubTemplates = `
{{define "priceSummary"}}{{if .Rows}}<div class="table-wrap data-table table-stack">
  <table>
    <caption>Resumo por combustível{{if .Period}} na pesquisa da ANP de {{.Period}}{{end}}: postos na amostra, menor preço, média e maior preço; cálculo abastevo</caption>
    <thead><tr><th scope="col">Combustível</th><th scope="col" class="num">Postos na amostra</th><th scope="col" class="num">Menor preço</th><th scope="col" class="num">Média</th><th scope="col" class="num">Maior preço</th><th scope="col" class="go"><span class="search-label">Abrir</span></th></tr></thead>
    <tbody>{{range .Rows}}<tr{{if .FuelHref}} data-href="{{.FuelHref}}"{{end}}>
      <td data-label="Combustível">{{if .FuelHref}}<a class="row-title" href="{{.FuelHref}}">{{.Fuel}}</a>{{else}}<span class="row-title">{{.Fuel}}</span>{{end}}{{if ne .Unit "L"}} <span class="unit">por {{unitShort .Unit}}</span>{{end}}{{if .Insufficient}} <span class="tag tag-warn">amostra pequena</span>{{end}}</td>
      <td class="num" data-label="Postos na amostra">{{group .Stations}}</td>
      <td class="num" data-label="Menor preço">{{brl .Min}}</td>
      <td class="num mean" data-label="Média">{{if .HasMean}}{{brl .Mean}}{{else}}—{{end}}</td>
      <td class="num" data-label="Maior preço">{{brl .Max}}</td>
      <td class="go">{{if .FuelHref}}<a href="{{.FuelHref}}" tabindex="-1" aria-hidden="true"><span class="ico ico-arrow"></span></a>{{end}}</td>
    </tr>{{end}}</tbody>
  </table>
</div>
<details class="more-detail"><summary>Observações e dispersão de cada combustível</summary>{{template "summary" .}}</details>{{else}}<div class="note"><span class="ico ico-info" aria-hidden="true"></span><div><strong>Sem resumo nesta pesquisa.</strong><p>Não há observações compatíveis para este recorte.</p></div></div>{{end}}{{end}}

{{define "stateRows"}}<ul class="rows rows-columns">{{range .}}<li><a href="{{.Href}}">{{.Name}} ({{.Code}})</a><span class="row-meta">{{.Stations}} {{plural .Stations "posto" "postos"}} na amostra · {{.Fuels}} combustíveis/unidades</span></li>{{end}}</ul>{{end}}

{{define "consultar"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <div class="page-head">
    <div>
      <h1>Consultar preços de combustíveis</h1>
      <p>Busque por posto, CNPJ, cidade ou estado.</p>
    </div>
  </div>
  <form class="finder-form" data-portal-finder data-shard-base="/dados/busca/" data-release="{{.SearchRelease}}" action="/consultar/" method="get" role="search">
    <label class="search-label" for="portal-q">Buscar posto, CNPJ, cidade ou estado</label>
    <div class="finder search-box">
      <span class="ico ico-search" aria-hidden="true"></span>
      <input id="portal-q" name="q" data-finder-input type="search" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="portal-suggestions" placeholder="Ex.: Shell, 04.218.406/0001-04, Sorriso ou Mato Grosso">
      <button class="search-clear" type="button" data-finder-clear aria-label="Limpar busca" hidden><span class="ico ico-close" aria-hidden="true"></span></button>
      <button class="button" type="submit">Buscar</button>
      <ul id="portal-suggestions" class="suggestions" role="listbox" aria-label="Sugestões" data-finder-suggestions hidden></ul>
    </div>
    <p class="survey-line"><span><span class="ico ico-calendar" aria-hidden="true"></span>{{if .Period}}Pesquisa ANP · {{surveyLabel}}{{else}}Sem pesquisa publicada{{end}}</span><span>Os preços podem ter mudado desde a coleta.</span></p>
    <div class="scope-chip" data-finder-scope hidden></div>
    <p class="muted" data-address-hint hidden>Escolha uma cidade para filtrar por rua, bairro ou rodovia.</p>
    <div data-address-controls hidden>
      <p><label for="portal-address">Endereço do posto</label>
        <input id="portal-address" data-address-input type="search" maxlength="80" autocomplete="off" spellcheck="false" aria-describedby="address-privacy" placeholder="Ex. Av. Brasil, 120 ou BR-101"></p>
      <p id="address-privacy" class="muted">Use o endereço público do posto. A busca fica neste navegador.</p>
      <button type="button" class="link-button" data-address-suggest hidden></button>
    </div>
    <div class="section-head results-head" data-finder-head hidden>
      <h2><span data-finder-title></span><span class="count" data-finder-count></span></h2>
      <div class="results-controls">
        <select data-finder-fuel aria-label="Combustível">{{range .SearchFuels}}<option value="{{.Code}}">{{.Label}}</option>{{end}}</select>
        <select data-finder-order aria-label="Ordem"><option value="asc">Menor preço</option><option value="desc">Maior preço</option><option value="name">Nome do posto</option></select>
      </div>
    </div>
    <p data-finder-status role="status" aria-live="polite"></p>
    <ul class="rows station-list station-results" data-finder-results aria-label="Resultados da busca"></ul>
    <button class="show-all" type="button" data-finder-all hidden></button>
  </form>
  <noscript><p class="muted">A busca interativa requer JavaScript. Use a navegação por estado abaixo.</p></noscript>
  <h2>Estados com resumo</h2>
  {{if .States}}{{template "stateRows" .States}}{{else}}<div class="note"><span class="ico ico-info" aria-hidden="true"></span><div><strong>Sem preços nesta publicação.</strong><p>A pesquisa mais recente não tem observações publicadas.</p></div></div>{{end}}
  <h2>Resumo nacional</h2>
  {{template "priceSummary" (summaryTable .National .Period)}}
  {{template "modules" .}}
  <div class="source"><p>{{template "anpPriceSource"}}{{if .Period}}, pesquisa de {{.Period}}{{end}}.</p></div>
</main>
{{template "foot" .}}{{end}}

{{define "precos"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <div class="page-head">
    <div>
      <h1>Preços por combustível</h1>
      {{if .Answer}}<p class="lead" data-answer>{{.Answer}}</p>{{else}}<p>Compare os preços encontrados nos postos pesquisados pela ANP.</p>{{end}}
    </div>
  </div>
  <div class="head-controls">
    <div class="head-filters">
      {{if .States}}<details class="picker" name="hub-picker"><summary><span class="ico ico-pin" aria-hidden="true"></span><span class="search-label">Região: </span>Brasil</summary><ul><li><a href="/precos/" aria-current="page">Brasil</a></li>{{range .States}}<li><a href="{{.Href}}">{{.Name}} ({{.Code}})</a></li>{{end}}</ul></details>{{end}}
      {{if .Period}}<p class="chip"><span class="ico ico-calendar" aria-hidden="true"></span><span class="search-label">Pesquisa de </span>{{surveyLabel}}</p>{{end}}
    </div>
    <a class="quiet-link" href="/metodologia/#media-da-amostra">Como calculamos a média</a>
  </div>
  <h2>Resumo nacional</h2>
  {{template "priceSummary" (summaryTable .National .Period)}}
  <p class="note-inline"><span class="ico ico-info" aria-hidden="true"></span><span>Cálculo do Abastevo com dados da ANP, em R$ por litro salvo indicação. Os preços podem ter mudado desde a coleta, e a amostra não cobre todos os postos.</span></p>
  <p class="arrow-row">{{if .MarketHref}}<a class="arrow-link" href="{{.MarketHref}}">Ver a frota do Brasil no Abastevo Mercado <span class="ico ico-arrow" aria-hidden="true"></span></a>{{end}}{{if .SearchFuels}}<a class="arrow-link" href="#explorar-precos">Ver preços posto a posto <span class="ico ico-arrow" aria-hidden="true"></span></a>{{end}}{{if .States}}<a class="arrow-link" href="#estados">Comparar por estado <span class="ico ico-arrow" aria-hidden="true"></span></a>{{end}}</p>
  {{if .SearchFuels}}<section class="explorer" data-portal-prices data-prices-state="loading" data-shard-base="/dados/busca/" data-release="{{.SearchRelease}}" aria-labelledby="explorar-precos">
    <h2 id="explorar-precos">Explorar preços por combustível</h2>
    <div class="form-row">
      <div><label for="prices-fuel">Combustível</label><select id="prices-fuel" data-prices-fuel>{{range .SearchFuels}}<option value="{{.Code}}">{{.Label}} ({{.Count}} postos)</option>{{end}}</select></div>
      <div><label for="prices-order">Ordem</label><select id="prices-order" data-prices-order><option value="asc">Menor preço primeiro</option><option value="desc">Maior preço primeiro</option></select></div>
      <div class="finder"><label for="prices-q">Posto, CNPJ, cidade ou estado</label><input id="prices-q" data-finder-input type="search" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="prices-suggestions" placeholder="Ex.: Sorriso, Paraná ou Ipiranga"><ul id="prices-suggestions" class="suggestions" role="listbox" aria-label="Sugestões" data-finder-suggestions hidden></ul></div>
    </div>
    <div class="scope-chip" data-finder-scope hidden></div>
    <p class="muted" data-prices-status role="status" aria-live="polite">A busca interativa requer JavaScript; os resumos acima funcionam sem ela.</p>
    <div class="table-wrap" data-prices-results role="region" aria-labelledby="prices-caption"><table data-prices-table hidden><caption id="prices-caption">Preço de cada posto na pesquisa ANP mais recente; não é preço ao vivo</caption><thead><tr><th scope="col">Posto</th><th scope="col">Cidade/UF</th><th scope="col" class="num">Preço</th><th scope="col">Coleta</th></tr></thead><tbody data-prices-body></tbody></table></div>
  </section>{{end}}
  {{if .FuelHubs}}<h2>Preço por combustível</h2>
  <ul class="rows">{{range .FuelHubs}}<li><a href="{{.Href}}">Preço {{if eq .Code "GASOLINE_REGULAR" "GASOLINE_ADDITIVED" "GASOLINE_PREMIUM_GRADE"}}da{{else}}do{{end}} {{.Label}} por estado</a><span class="row-meta">{{brl .Min}} a {{brl .Max}} por {{unitShort .Unit}} na amostra nacional</span></li>{{end}}{{if .ParityHref}}<li><a href="{{.ParityHref}}">Etanol ou gasolina por estado e cidade</a><span class="row-meta">Relação entre as médias da amostra</span></li>{{end}}{{if .BulletinHref}}<li><a href="{{.BulletinHref}}">Boletim da gasolina por estado</a><span class="row-meta">Cidade com a menor e com a maior média em cada estado</span></li>{{end}}</ul>{{end}}
  <h2 id="estados">Estados</h2>
  {{if .States}}{{template "stateRows" .States}}{{else}}<div class="note"><span class="ico ico-info" aria-hidden="true"></span><div><strong>Sem resumo estadual.</strong></div></div>{{end}}
  <h2>Menores preços encontrados na amostra</h2>
  {{if .Rankings}}{{range .Rankings}}{{template "ranking" .}}{{end}}{{else}}<div class="note"><span class="ico ico-info" aria-hidden="true"></span><div><strong>Sem ranking nacional.</strong><p>Não há postos suficientes para este recorte.</p></div></div>{{end}}
  {{template "modules" .}}
  <p>Resumo derivado; não é uma estatística oficial da ANP nem um preço ao vivo.</p>
  {{template "priceSource" .}}
</main>
{{template "foot" .}}{{end}}

{{define "fiscalizacao"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <div class="page-head ruled">
    <div>
      <h1>Fiscalização da ANP</h1>
      <p>Consulte as multas registradas pela ANP e a situação de cada processo.</p>
    </div>
    {{if .HasData}}<p class="chip page-head-aside"><span class="ico ico-calendar" aria-hidden="true"></span>Edição {{.Manifest.Edition}}</p>{{end}}
  </div>
  {{if .HasData}}
  <dl class="stat-strip">
    <div><dt>Registros na edição</dt><dd>{{group .Total}}</dd></div>
    <div><dt>Com posto identificado</dt><dd>{{group .Linked}}</dd></div>
    <div><dt>Sem vínculo confirmado</dt><dd>{{group .Unmatched}}</dd><dd class="stat-detail">Sem correspondência, outra filial ou sucessão em análise; nenhum posto é exibido.</dd></div>
    <div><dt>Vínculos ambíguos</dt><dd>{{group .Ambiguous}}</dd><dd class="stat-detail">Mais de um posto possível; nenhum é exibido.</dd></div>
  </dl>
  {{if and .SearchRelease (eq .Page 1)}}<section class="explorer" data-portal-fiscal data-shard-base="/dados/busca/" data-release="{{.SearchRelease}}" aria-labelledby="buscar-registros">
    <div class="section-head"><h2 id="buscar-registros">Buscar registros</h2><button class="quiet-link" type="button" data-fiscal-clear>Limpar filtros</button></div>
    <form class="fiscal-search" data-fiscal-form role="search">
      <div class="finder"><label for="fiscal-q">Posto ou CNPJ</label><span class="field-icon"><span class="ico ico-search" aria-hidden="true"></span><input id="fiscal-q" data-finder-input type="search" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="fiscal-suggestions" placeholder="Nome ou CNPJ"></span><ul id="fiscal-suggestions" class="suggestions" role="listbox" aria-label="Sugestões" data-finder-suggestions hidden></ul></div>
      <div><label for="fiscal-state">Estado</label><select id="fiscal-state" data-fiscal-state disabled><option value="">Carregando estados…</option></select></div>
      <div><label for="fiscal-city">Cidade</label><select id="fiscal-city" data-fiscal-city disabled><option value="">Selecione um estado primeiro</option></select></div>
      <button class="button" type="submit">Buscar</button>
    </form>
    <div class="scope-chip" data-finder-scope hidden></div>
    <p class="muted" data-fiscal-status role="status" aria-live="polite">A busca interativa requer JavaScript; a lista paginada abaixo funciona sem ela.</p>
    <ul class="rows station-list fiscal-results" data-fiscal-results aria-label="Registros encontrados"></ul>
    <button class="button button-secondary" type="button" data-fiscal-more hidden>Mostrar mais registros</button>
  </section>{{end}}
  <div class="note">
    <span class="ico ico-info" aria-hidden="true"></span>
    <div>
      <strong>Como interpretar uma multa</strong>
      <p>Uma multa pode estar em recurso. O registro, por si só, não comprova adulteração nem interdição atual.</p>
      <details><summary>O que o registro não mostra</summary><p>O status é o texto da fonte. Uma multa ou ação não prova adulteração, interdição atual ou culpa definitiva. Ausência de registro não é certidão negativa. A data de vencimento não é a data da ocorrência nem prova de propriedade. O vínculo é a decisão de empresa atual na data indicada, não um histórico de propriedade.</p></details>
      <a class="arrow-link" href="https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos" target="_blank" rel="noopener">Ver fonte da ANP <span class="ico ico-external" aria-hidden="true"></span></a>
    </div>
  </div>
  <section data-fiscal-directory>
    <h2>Registros da edição{{if gt .Pages 1}} — página {{.Page}} de {{.Pages}}{{end}}</h2>
    {{if .Records}}<div class="table-wrap data-table table-stack"><table>
      <caption>Multas aplicadas; uma linha por evento; vínculo de posto apenas quando decidido com segurança</caption>
      <thead><tr><th scope="col">CNPJ</th><th scope="col">Status</th><th scope="col">Processo</th><th scope="col" class="num">Valor</th><th scope="col">Vencimento</th><th scope="col">Decisão</th><th scope="col">Vínculo</th><th scope="col">Detalhe</th></tr></thead>
      <tbody>{{range .Records}}<tr>
        <td data-label="CNPJ">{{.CNPJ}}</td><td data-label="Status">{{.Status}}</td><td data-label="Processo">{{if .Proceeding}}{{.Proceeding}}{{else}}—{{end}}</td>
        <td class="num" data-label="Valor">{{if .Amount}}{{.Amount}}{{else}}—{{end}}</td>
        <td data-label="Vencimento">{{if .DueOn}}{{.DueOn}}{{else}}—{{end}}</td>
        <td data-label="Decisão">{{if .DecidedOn}}{{.DecidedOn}}{{else}}{{if .AsOf}}{{.AsOf}}{{else}}—{{end}}{{end}}</td>
        <td data-label="Vínculo">{{if .StationHref}}<span><a href="{{.StationHref}}">{{.StationName}}</a>{{if .StationLegalName}}{{template "nameBreak"}}<small class="station-legal-name muted">{{.StationLegalName}}</small>{{end}}</span>{{else}}{{.AssociationLabel}}{{end}}</td>
        <td data-label="Detalhe"><a href="/fiscalizacao/registro/{{.RecordID}}/">Abrir</a></td>
      </tr>{{end}}</tbody>
    </table></div>{{else}}<div class="note"><span class="ico ico-info" aria-hidden="true"></span><div><strong>Sem registros oficiais nesta edição.</strong></div></div>{{end}}
    <p class="arrow-row">{{if .PrevHref}}<a class="arrow-link" href="{{.PrevHref}}">Página anterior</a>{{end}}{{if .NextHref}}<a class="arrow-link" href="{{.NextHref}}">Próxima página <span class="ico ico-arrow" aria-hidden="true"></span></a>{{end}}</p>
  </section>
  {{template "modules" .}}
  <div class="source"><p data-citation>{{template "anpFinesSource"}}, edição {{.Manifest.Edition}}. Organização: Abastevo.{{template "citationAddress" .}}</p><p class="muted">Período {{.Manifest.SourcePeriod}} · clock {{.Manifest.SourceClockValue}} ({{.Manifest.SourceClockPrecision}}).</p><details><summary>Detalhes da publicação</summary><p class="muted source-url">Revisão {{.Manifest.RevisionID}} · lease {{.Manifest.LeaseID}} · checksum {{.Manifest.SourceChecksum}} · política {{.Manifest.AssociationPolicy}}/{{.Manifest.AssociationScope}} · decisão {{.Manifest.AssociationDecisionDay}}.</p></details></div>
  <div class="links"><a href="/metodologia/">Metodologia e fontes</a>{{if .OfficialOnly}}{{else}}<a href="/consultar/">Consultar preços</a>{{end}}</div>
  {{else}}
  <div class="note"><span class="ico ico-info" aria-hidden="true"></span><div><strong>Fiscalização ainda não disponível</strong><p>Este recorte depende da aceitação do fluxo oficial de fiscalização e da associação segura ao posto. Até lá, nenhum registro é exibido.</p><p>O adaptador oficial existe como contrato local, mas o fluxo ao vivo, a cobertura completa e a associação segura ao posto ainda não foram aceitos. Publicar uma lista parcial ou inventar registros seria pior do que dizer “ainda não disponível”.</p></div></div>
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

{{define "curiosidades"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <div class="page-head ruled">
    <div>
      <h1>Curiosidades da pesquisa</h1>
      <p>Veja o que os dados da ANP mostram sobre preços e cobertura.</p>
    </div>
    {{if .Period}}<p class="chip page-head-aside"><span class="ico ico-calendar" aria-hidden="true"></span><span class="search-label">Pesquisa de </span>{{surveyLabel}}</p>{{end}}
  </div>
  <div class="split split-40">
    {{with .Featured}}<section class="feature-card">
      <h2>{{.Question}}</h2>
      {{if .Figure}}<p class="figure"><strong>{{.Figure}}</strong> <span>{{.FigureUnit}}</span></p>{{end}}
      <p>{{if .Summary}}{{.Summary}}{{else}}{{.Answer}}{{end}}</p>
      {{if .Caveat}}<p class="feature-caveat">{{.Caveat}}</p>{{end}}
      {{if .Summary}}<details><summary>Como contamos</summary><p>{{.Answer}}</p><p>{{.Formula}}</p></details>{{end}}
      <a class="arrow-link" href="{{.SourceHref}}">Como funciona a pesquisa <span class="ico ico-arrow" aria-hidden="true"></span></a>
    </section>{{end}}
    {{if .Others}}<section aria-labelledby="outras-perguntas">
      <h2 id="outras-perguntas">Outras perguntas</h2>
      <div class="faq-list">{{range $i, $c := .Others}}<details{{if eq $i 0}} open{{end}}><summary>{{$c.Question}}</summary><div class="faq-body"><p>{{$c.Answer}}</p>{{if $c.Caveat}}<p class="qa-meta">{{$c.Caveat}}</p>{{end}}<p class="qa-meta">{{$c.Formula}}{{if $c.SourceHref}} <a href="{{$c.SourceHref}}">Método e fonte</a>{{end}}</p></div></details>{{end}}</div>
    </section>{{end}}
  </div>
  <div class="page-foot"><p>Fonte: ANP · Cálculos do Abastevo. Estes recortes também estão em CSV no <a href="{{.DownloadsHref}}">diretório de downloads</a>.</p></div>
  {{template "modules" .}}
</main>
{{template "foot" .}}{{end}}

{{define "forumSearch"}}<div class="forum-search" role="search" data-forum-search hidden><span class="ico ico-search" aria-hidden="true"></span><input type="search" data-forum-query maxlength="80" autocomplete="off" aria-label="{{.}}" placeholder="{{.}}"></div>{{end}}

{{define "forumMedia"}}{{if .Image}}<img class="feature-media" src="{{.Image.Src}}" srcset="{{.Image.Srcset}}" sizes="(min-width: 60rem) 42rem, 100vw" width="789" height="426" alt="" decoding="async">{{else}}<span class="feature-fallback" aria-hidden="true"><span class="ico ico-pump"></span></span>{{end}}{{end}}

{{define "forumHub"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap" data-portal-forum data-forum-total="{{.Total}}">
  <div class="page-head ruled">
    <div>
      <h1>Fórum Abastevo</h1>
      <p>Artigos da equipe Abastevo sobre combustíveis, economia e mobilidade.</p>
    </div>
    {{template "forumSearch" "Buscar publicações"}}
  </div>
  <p class="forum-results-status" data-forum-status role="status" aria-live="polite"></p>
  <ul class="rows post-rows" data-forum-results aria-label="Resultados da busca" hidden></ul>
  <div class="forum-hub" data-forum-browse>
    <div class="split split-55">
      {{with .Featured}}<article class="feature-post" data-forum-item>
        {{template "forumMedia" .}}
        <p class="post-meta">{{.CategoryName}} · {{.DayShort}}</p>
        <h2><a href="{{.Route}}">{{.Title}}</a></h2>
        {{if .Excerpt}}<p>{{.Excerpt}}</p>{{end}}
        <span class="arrow-link" aria-hidden="true">Ler publicação <span class="ico ico-arrow"></span></span>
      </article>{{end}}
      {{if .More}}<section aria-labelledby="mais-publicacoes">
        <h2 id="mais-publicacoes">Mais publicações</h2>
        <ul class="rows post-rows">{{range .More}}<li data-forum-item><a href="{{.Route}}">{{.Title}}</a><span class="row-meta">{{.CategoryName}} · {{.DayShort}}</span></li>{{end}}</ul>
      </section>{{end}}
    </div>
    {{if .Rest}}<h2>Publicações anteriores</h2>
    <ul class="rows post-rows rows-columns">{{range .Rest}}<li data-forum-item><a href="{{.Route}}">{{.Title}}</a><span class="row-meta">{{.CategoryName}} · {{.DayShort}}</span></li>{{end}}</ul>{{end}}
    {{if gt .Total (len .Posts)}}<p class="muted">Exibindo as {{len .Posts}} publicações mais recentes de {{.Total}}; as demais estão nas categorias.</p>{{end}}
    <h2>Categorias</h2>
    <ul class="rows rows-columns">{{range .Categories}}<li><a data-forum-category href="{{.Route}}">{{.Name}}</a><span class="row-meta">{{.Count}} {{plural .Count "publicação" "publicações"}}</span></li>{{end}}</ul>
  </div>
  {{if .AppHref}}<p><a class="arrow-link" href="{{.AppHref}}">Acompanhe o fórum e os preços no aplicativo abastevo <span class="ico ico-arrow" aria-hidden="true"></span></a></p>{{end}}
  {{template "modules" .}}
  <div class="source"><p>Publicações editoriais da Equipe abastevo. Os preços continuam nas páginas de cada cidade, sempre com fonte e data da pesquisa ANP.</p></div>
  <div class="links"><a href="/precos/">Preços por região</a><a href="/consultar/">Consultar postos</a><a href="/metodologia/">Metodologia e fontes</a></div>
</main>
{{template "foot" .}}{{end}}

{{define "docIndex"}}<details class="doc-index" data-doc-index open><summary>{{.Title}}</summary><nav aria-label="{{.Title}}"><ul>{{range .Links}}<li><a href="{{.Href}}">{{.Label}}</a></li>{{end}}</ul></nav></details>{{end}}

{{define "metodologia"}}{{template "head" .}}{{template "crumbs" .}}
<main id="conteudo" class="wrap">
  <div class="page-head ruled">
    <div>
      <h1>Metodologia e fontes</h1>
      <p>De onde vêm os dados, como calculamos os preços e quais são os limites da pesquisa.</p>
    </div>
  </div>
  <div class="doc-layout">
    {{template "docIndex" .Index}}
    <div class="doc-content">
      <section id="fontes">
        <h2>Fontes dos dados</h2>
        {{if not .OfficialOnly}}<div class="doc-block">
          <h3>Preços dos combustíveis</h3>
          <p>Levantamento de Preços de Combustíveis da ANP, com o arquivo de cada posto por semana. A ANP pesquisa uma amostra de postos; o período e a data de coleta vêm da fonte.</p>
        </div>
        <div class="doc-block">
          <h3>Cadastro de postos</h3>
          <p>Nomes, endereços e CNPJs vêm do cadastro de revendedores da ANP, reutilizado pelo Directory. O identificador canônico e o CNPJ completo são preservados; um CNPJ inválido não é inventado.</p>
        </div>{{end}}
        <div class="doc-block">
          <h3>Multas e fiscalização</h3>
          {{if .Fiscal}}<p>Os registros vêm da ANP (multas aplicadas, edição {{.Fiscal.Edition}}). O Abastevo mostra a situação informada de cada processo, sem atribuir nota de risco ao posto. Veja a <a href="/fiscalizacao/">fiscalização publicada</a>.</p>{{else}}<p>Nenhuma edição oficial de fiscalização está publicada neste momento; nenhum registro é exibido ou inferido. Não há score de risco.</p>{{end}}
        </div>
        {{if not .OfficialOnly}}<div class="note"><span class="ico ico-calendar" aria-hidden="true"></span><div><strong>Atenção à data da coleta</strong><p>O preço exibido é o encontrado no dia da pesquisa e pode ter mudado. Não é preço ao vivo.</p></div></div>{{end}}
      </section>
      <section id="datas">
        <h2>Datas da pesquisa</h2>
        <ul>
          <li><strong>Coleta:</strong> data em que a ANP coletou o preço.</li>
          <li><strong>Pesquisa:</strong> semana de referência (início e fim).</li>
          <li><strong>Publicação Abastevo:</strong> quando o arquivo estático foi gerado.</li>
          <li><strong>Última verificação da fonte:</strong> separada da publicação; uma geração nova não rejuvenece a fonte.</li>
        </ul>
        <p>Um preço é sempre “encontrado na pesquisa de [período]”. Não é preço ao vivo e não garante disponibilidade atual.</p>
      </section>
      <section id="amostra">
        <h2>Amostra e rankings</h2>
        <ul>
          <li>A pesquisa é amostral; não cobre todos os postos nem todos os dias.</li>
          <li>Rankings são “menores preços encontrados nesta amostra e período”, com contagem de postos, empates e exclusões.</li>
          <li>Um município só recebe ranking com pelo menos 5 postos com observação; abaixo disso, mostramos amostra insuficiente.</li>
          <li>Semana ausente é lacuna, nunca preço zero. Um mínimo histórico não é uma oferta atual.</li>
          <li>A precisão dos preços é de até três casas decimais. Um valor da planilha com mais casas só entra quando a diferença vem do formato do arquivo.</li>
          {{if not .OfficialOnly}}<li>As condições e os direitos de uso dos dados estão nas <a href="/dados/#notas">notas da página de dados</a>.</li>{{end}}
        </ul>
      </section>
      <section id="media-da-amostra">
        <h2>Médias e comparações</h2>
        <h3>Média da amostra e comparação entre pesquisas</h3>
        <p>A média da amostra é a média simples do preço mais recente de cada posto da amostra, em cada combustível e recorte. Só aparece quando a amostra tem pelo menos 5 postos. É um cálculo do abastevo a partir dos dados da ANP, e não uma estatística oficial da agência. Na comparação entre duas pesquisas, a variação da amostra completa só é calculada quando os postos são os mesmos; quando a amostra muda, mostramos os números das duas pesquisas lado a lado, sem essa variação.</p>
        <p>Na página de gasolina comum de uma cidade, quando a amostra muda, comparamos também os postos presentes nas duas pesquisas, se as pesquisas são de semanas seguidas e pelo menos 5 desses postos têm preço nas duas. Contamos em quantos o preço subiu, caiu ou ficou igual. Na média desse grupo, consideramos alta ou queda a partir de 0,5%. Se retirar um único posto muda a conclusão, mostramos só as contagens. O resultado vale apenas para esses postos.</p>
        {{if .History}}<h3>Histórico de preços</h3>
        <p>O gráfico de 52 semanas e as páginas de histórico usam todos os postos da planilha da ANP com cidade conhecida, com pelo menos 5 postos por lugar e semana. A ANP não pesquisa sempre os mesmos postos. Por isso esses blocos mostram a diferença entre médias mesmo quando a amostra muda, ao contrário da comparação com a pesquisa anterior, e essa diferença não é a variação de preço dos mesmos postos.</p>{{end}}
        <h3>Dados oficiais e cálculos Abastevo</h3>
        <p>“Fonte: ANP” identifica o fato oficial. “Cálculo Abastevo” identifica mínimo, máximo, dispersão, médias e rankings derivados. Um resumo derivado não é uma estatística oficial da ANP e não é calculado pela média das médias municipais.</p>
      </section>
      <section id="fiscalizacao">
        <h2>Fiscalização</h2>
        <p>Uma multa pode estar em recurso. O registro, por si só, não comprova adulteração nem interdição atual, e a ausência de registro não é certidão negativa.</p>
        <p>A fiscalização só mostra registros de uma edição oficial aceita, com vínculo ao posto apenas quando decidido com segurança{{if not .Fiscal}}; sem edição aceita, a página explica a ausência e não inventa registros{{end}}.</p>
      </section>
      <section id="correcoes">
        <h2>Correções</h2>
        <h3>Correções e retiradas</h3>
        <p>Uma correção da fonte gera uma nova revisão; páginas, resumos e índices são reconstruídos a partir dela. Registros retirados não voltam por rollback. O portal não promete apagar cópias já baixadas por terceiros.</p>
        <h3>Privacidade e independência</h3>
        <p>Nenhuma consulta chama a API do Abastevo, a API da ANP ou o banco. O navegador baixa apenas arquivos estáticos públicos. Não publicamos CPF, fotos de usuários, GPS de colaboradores, documentos internos ou dados de conta. Pagamento ou patrocínio não altera a ordem dos preços nem os fatos oficiais.</p>
      </section>
    </div>
  </div>
  <div class="source">
    <p>{{if .OfficialOnly}}{{template "anpFinesSource"}}{{else}}{{template "anpPriceSource"}}{{end}}. Cálculo e exibição: Abastevo. Não afiliado à ANP. Código sob licença de atribuição visível Abastevo.</p>
    <p class="muted source-url">Snapshot: {{.InputHash}} · versão dos cálculos: abastevo-metrics-v1 · publicação: {{if .PublishedAt}}{{.PublishedAt}}{{else}}não publicada{{end}}</p>
  </div>
  {{template "modules" .}}
</main>
{{template "foot" .}}{{end}}
`
