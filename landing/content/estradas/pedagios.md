---
title: "Pedágios do Brasil: preço por estado e rodovia"
headline: "Pedágios do Brasil"
summary: "Veja quanto custa cada pedágio para carro, moto e caminhão, por estado e rodovia, com a fonte e a data de cada preço."
description: "Preço dos pedágios por estado e rodovia para carro, moto e caminhão, com concessionária, fonte e data. Busca gratuita e base aberta para baixar."
slug: pedagios
dataset: tolls
primaryQuery: "preço dos pedágios"
datePublished: 2026-12-21
dateModified: 2026-12-21
related:
  - /ferramentas/custo-de-viagem/
  - /free-flow/
  - /telefones-das-rodovias/
  - /ferramentas/calculadora-de-frete/
---

## De onde vem cada preço

Cada pedágio mostra a origem do valor. A ordem é sempre esta:

1. **Tabela oficial**: o valor está na tabela da ANTT ou da ARTESP.
2. **Igual à tabela oficial**: o valor veio do OpenStreetMap e é o mesmo da
   tabela da concessão.
3. **Informado no OpenStreetMap**: alguém conferiu o valor no mapa aberto nos
   últimos 12 meses.
4. **Não confirmado**: o valor é mais antigo ou não tem data.
5. **Sem preço publicado**: ninguém divulgou o valor. Não quer dizer que a
   passagem é grátis.

## Quanto cada veículo paga

| Veículo | Conta |
| --- | --- |
| Moto | valor da moto |
| Carro | valor do carro |
| Carro com reboque, 3 eixos | valor do carro × 1,5 |
| Carro com reboque, 4 eixos | valor do carro × 2 |
| Caminhão ou ônibus | valor por eixo × número de eixos |
: Como o pedágio muda com o veículo

Para somar os pedágios entre duas cidades, use a
[calculadora de custo de viagem](/ferramentas/custo-de-viagem/). Ela considera
o sentido da estrada e mostra o que ficou sem preço.

## O que pode mudar

As tarifas são reajustadas ao longo do ano, em datas diferentes para cada
concessão. O valor que vale é o da placa na praça ou do site da
concessionária. Achou um erro? Corrija no
[OpenStreetMap](https://www.openstreetmap.org/) ou avise nas
[issues do projeto no GitHub](https://github.com/AlexandreZanata/abastevo/issues).

## Fontes

- [ANTT: dados abertos das praças de pedágio](https://dados.antt.gov.br/dataset/praca-de-pedagio)
- [ARTESP: rodovias concedidas de São Paulo](https://www.artesp.sp.gov.br/)
- [OpenStreetMap: licença e atribuição](https://www.openstreetmap.org/copyright)
