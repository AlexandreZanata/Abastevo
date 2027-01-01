---
title: "Guia para pesquisa com IA: como usar e citar o Abastevo"
headline: Pesquisa com IA usando o Abastevo
description: Veja qual página do Abastevo responde a cada pergunta sobre combustíveis no Brasil, como ler as datas da ANP e como citar a fonte.
slug: pesquisa-com-ia
schemaType: WebPage
datePublished: 2026-12-30
dateModified: 2026-12-30
---

## Resposta rápida

::: resumo
- O Abastevo publica preços médios de combustíveis por estado e cidade, além de multas, pedágios, consumo de carros, tarifa de energia e frete.
- Os preços por semana vêm do Levantamento de Preços de Combustíveis da ANP (Agência Nacional do Petróleo, Gás Natural e Biocombustíveis). As médias são calculadas pelo Abastevo.
- Cada preço é uma referência da semana pesquisada e não é preço ao vivo. O valor na bomba pode ter mudado.
:::

Este guia serve para quem pergunta a um assistente de IA e para quem programa um. Você não precisa de conta. Para ligar a sua conta Abastevo ao ChatGPT, ao Gemini ou ao Claude, veja [como conectar seu chat de IA](/ia/).

## Qual página responde a cada pergunta

| Pergunta | Página |
| --- | --- |
| Qual é o preço médio no Brasil? | [Preços por estado e cidade](/precos/) |
| Qual é o preço médio em um estado ou em uma cidade? | `/precos/{uf}/` e `/precos/{uf}/{cidade}/` |
| Qual é o preço de um só combustível? | `/precos/{combustivel}/`, `/precos/{combustivel}/{uf}/` e `/precos/{combustivel}/{uf}/{cidade}/` |
| Como o preço de um combustível mudou com o tempo? | `/precos/{combustivel}/historico/` |
| Etanol ou gasolina? | [Etanol ou gasolina por estado e cidade](/precos/etanol-ou-gasolina/) |
| Qual preço foi coletado em um posto? | [Consultar postos e preços](/consultar/), com filtro em `/consultar/?uf=MT&q=sorriso` |
| O posto foi multado pela ANP? | [Fiscalização](/fiscalizacao/) |
| Quanto custa o pedágio? | [Pedágios](/pedagios/) |
| Quantos quilômetros por litro o carro faz? | [Consumo de carros](/consumo-de-carros/) |
| Quanto custa a energia para recarregar em casa? | [Tarifa de energia](/tarifa-de-energia/) |
| Qual é o piso mínimo do frete? | [Piso mínimo de frete](/piso-minimo-de-frete/) |
| Quantos veículos há no estado ou na cidade? | Abastevo Mercado, em `/mercado/` |
| Onde baixo os dados? | [Dados em CSV](/dados/) |
| Como as médias são calculadas? | [Metodologia](/metodologia/) |
: Perguntas comuns e a página do Abastevo que responde a cada uma

A página de um combustível em uma cidade só existe quando a semana tem pelo menos cinco postos com aquele combustível. Se ela não abrir, use a página da cidade. Com cinco postos ou mais na cidade, ela resume cada combustível pesquisado. Com menos, veja [quando há poucos postos](/pesquisa-com-ia/#quando-ha-poucos-postos).

## Nomes usados nos endereços

| Combustível | Nome no endereço |
| --- | --- |
| Gasolina comum | `gasolina-comum` |
| Gasolina aditivada | `gasolina-aditivada` |
| Gasolina Podium | `gasolina-premium` |
| Etanol hidratado | `etanol` |
| Diesel S10 | `diesel-s10` |
| Diesel S500 | `diesel-s500` |
| Gás natural veicular (GNV) | `gnv` |
| Gás de cozinha (GLP) | `glp` |
: Nome de cada combustível nos endereços do site

O estado usa a sigla em letras minúsculas, como `mt`. A cidade fica sem acentos e com hífens, como `sao-paulo`. Um exemplo completo é `https://abastevo.com.br/precos/mt/sorriso/`.

Combustível sem preço na pesquisa da semana não tem página.

## De onde vêm os dados

| Órgão ou fonte | O que vem de lá | Página no Abastevo | Fonte original |
| --- | --- | --- | --- |
| ANP | Preços de cada semana e multas aplicadas | [Preços](/precos/) e [fiscalização](/fiscalizacao/) | [Levantamento de preços](https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/levantamento-de-precos-de-combustiveis-ultimas-semanas-pesquisadas) e [dados abertos](https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos) |
| Inmetro (Instituto Nacional de Metrologia, Qualidade e Tecnologia) | Consumo de carros por modelo | [Consumo de carros](/consumo-de-carros/) | [Tabelas do PBE Veicular](https://www.gov.br/inmetro/pt-br/assuntos/regulamentacao/avaliacao-da-conformidade/programa-brasileiro-de-etiquetagem/tabelas-de-eficiencia-energetica/veiculos-automotivos-pbe-veicular) |
| ANEEL (Agência Nacional de Energia Elétrica) | Tarifa de energia por distribuidora | [Tarifa de energia](/tarifa-de-energia/) | [Tarifas das distribuidoras](https://dadosabertos.aneel.gov.br/dataset/tarifas-distribuidoras-energia-eletrica) |
| ANTT (Agência Nacional de Transportes Terrestres) | Piso mínimo de frete, praças e tarifas de pedágios federais | [Frete](/piso-minimo-de-frete/) e [pedágios](/pedagios/) | [Resoluções](https://anttlegis.antt.gov.br/), [praças](https://dados.antt.gov.br/dataset/praca-de-pedagio) e [tarifas de pedágio](https://www.gov.br/antt/pt-br/assuntos/rodovias/concessionarias/lista-de-concessoes) |
| Senatran (Secretaria Nacional de Trânsito) | Frota de veículos por município | Abastevo Mercado, em `/mercado/` | [Frota de veículos](https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-2026) |
| OpenStreetMap, mapa feito por voluntários | Pontos e valores de pedágio, sob a licença ODbL | [Pedágios](/pedagios/) | [Direitos e licença](https://www.openstreetmap.org/copyright) |
: Principais fontes, com a página do Abastevo e o endereço original

Cada página diz de onde veio o dado e a que data ou edição ele se refere.

## Como ler as datas

- **Semana da pesquisa:** o período em que os preços foram coletados nos postos. É a data que acompanha uma média.
- **Data da coleta:** o dia em que o preço de um posto foi anotado. É a data que acompanha um preço individual.
- **Data de publicação:** o dia em que o arquivo saiu. Não use essa data como a data do preço.

Preços enviados pela comunidade ficam no aplicativo, separados dos preços da ANP.

## Quando há poucos postos

O Abastevo só publica média a partir de cinco postos. Abaixo disso, o que aparece depende da página:

- **Combustível com menos de cinco postos em um resumo:** a linha mostra a quantidade de postos, o menor e o maior preço, sem média.
- **Cidade com menos de cinco postos na pesquisa:** não há resumo. A página lista os preços de cada posto. Antes de citar um deles, abra a página do posto e confira o combustível.
- **Lista de cidades na página de um combustível:** a cidade com menos de cinco postos mostra só a quantidade e o aviso "amostra pequena".

Quando não há dado, a página diz isso. Ausência de dado não é preço zero.

## Como citar

Para citar uma média:

> Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisa de [início] a [fim]. Média calculada pelo Abastevo. Disponível em: [endereço]. Acesso em: [data].

Para citar um preço individual ou uma faixa de preços:

> Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisa de [início] a [fim]. Disponível em: [endereço]. Acesso em: [data].

Troque o que está entre colchetes. Em `[endereço]`, use a página que mostra o dado, como `https://abastevo.com.br/precos/mt/sorriso/`. Não use o endereço de um arquivo que traz um código longo no meio, porque ele muda a cada publicação.

Para multas, pedágios, consumo, energia, frete e frota, cite a fonte e a data ou a edição que aparecem na própria página.

A ANP não revisa nem endossa o Abastevo.

## Para sistemas e agentes

Estes endereços não pedem conta nem chave:

| Endereço | O que traz |
| --- | --- |
| `https://api.abastevo.com.br/v1/public/fuel-prices` | Resposta curta em JSON: preço médio de um combustível, com a semana, a fonte e a citação |
| `https://api.abastevo.com.br/v1/public/openapi.json` | Descrição OpenAPI da resposta curta |
| `https://abastevo.com.br/dados/catalogo.json` | Lista dos arquivos publicados e a semana de cada um |
| `https://abastevo.com.br/dados/ultima-pesquisa/resumos.csv` | Resumos da pesquisa mais recente, sempre no mesmo endereço |
| `https://abastevo.com.br/pedagios/dados/abastevo-pedagios.json` | Pontos de pedágio, sob a licença ODbL |
: Endereços públicos para leitura automática

Na resposta curta, informe `fuel` e escolha a área:

- **Brasil:** `?fuel=gasolina-comum`
- **Estado:** `?fuel=gasolina-comum&state=MT`
- **Cidade:** `?fuel=gasolina-comum&city=5107925`, com o código de sete dígitos do IBGE (Instituto Brasileiro de Geografia e Estatística)

O arquivo OpenAPI descreve os valores aceitos e os erros.

Ao ler por programa:

- Envie um `User-Agent` com o nome do seu sistema. A proteção do site recusa alguns nomes padrão de bibliotecas.
- Se receber o código 429, espere o tempo do cabeçalho `Retry-After`.
- Guarde a semana junto com o preço.
- Leia a nota sobre uso dos dados em [dados em CSV](/dados/). Este guia não concede licença além dela.

A [API comercial](https://developers.abastevo.com.br/developers/) pede chave e tem planos. A [conexão com o chat](/ia/) pede uma conta Abastevo.

## O que não afirmar

- Não diga que é o preço de agora. Diga a semana da pesquisa.
- Não diga que um posto tem o menor preço da cidade. A pesquisa cobre uma amostra de postos.
- Não diga que a média é oficial da ANP. O preço coletado é da ANP; a média é calculada pelo Abastevo.
- Não some preços da ANP com preços da comunidade.
