# Press bulletin

Monthly owner routine that sends the gasoline bulletin
([B-BR-SEO-13](../enterprise/portal-routes.md)) to newsrooms. It is manual:
nothing in the product sends email or posts on the owner's behalf.

## What journalists get

`https://abastevo.com.br/precos/boletim-gasolina/`. It always shows the
newest ANP survey in the portal: the regular gasoline sample mean of Brazil
and of each state, and the city with the lowest and the highest mean in each
state. A city needs at least 5 surveyed stations. The page ends with a ready
"Como citar" line.

Each survey week of the export window also has its own address,
`/precos/boletim-gasolina/{date}/` (the last day of the survey), linked from
the page. It is not indexed and it disappears when the week leaves the window,
so send the main address above.

## Each month

1. In the first week of the month, open the page and note the survey period
   in the lead. If the period is older than two weeks, the portal is behind:
   fix the release before sending anything.
2. For each target outlet, copy only its state's row: the state mean, the
   lowest and highest city, and the Brazil mean.
3. Send one personal email per outlet from the owner's own address, with the
   template below. Never send a mass email or a BCC list, and never attach
   ANP files: the page is the source to cite.
4. Answer questions with the page and [the methodology](https://abastevo.com.br/metodologia/).
   The means are an Abastevo calculation on the ANP sample. Never present
   them as an ANP statistic, a live price or "the cheapest city".

Targets, in order: regional newspapers and TV news sites per state, radio
news desks, consumer and auto sections of national outlets. Keep the contact
list outside Git: it is personal data.

## Template (pt-BR)

> **Assunto:** Gasolina em {UF}: {cidade A} tem a menor média e {cidade B} a maior (pesquisa ANP {período})
>
> Olá, {nome},
>
> Na pesquisa semanal da ANP de {período}, a média da amostra da gasolina
> comum em {estado} ficou em {média do estado} por litro. Entre as cidades
> pesquisadas com pelo menos 5 postos, {cidade A} teve a menor média
> ({valor A}) e {cidade B} a maior ({valor B}). No Brasil, a média foi
> {média Brasil}.
>
> A tabela de todos os estados está em
> https://abastevo.com.br/precos/boletim-gasolina/, com a linha de citação.
> As médias são um cálculo do Abastevo sobre a amostra da ANP, não uma
> estatística oficial da agência.
>
> Fico à disposição para explicar a metodologia.
>
> {assinatura}

## Weekly driver comparison

The Brazilian bulletin also includes ready-to-share copy for Cuiabá and
Várzea Grande when both meet the five-station threshold in the same ANP
week. It compares regular gasoline means for a 50 L reference before
travel costs. A missing sample suppresses the whole comparison. Check the
dates and source before sharing in a group that accepts the update.
