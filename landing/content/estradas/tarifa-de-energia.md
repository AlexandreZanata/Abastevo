---
title: "Tarifa de energia por distribuidora, sem impostos"
headline: "Tarifa de energia por distribuidora"
summary: "Quanto custa o kWh residencial em cada distribuidora, pela ANEEL, para calcular a recarga do carro em casa."
description: "Tarifa residencial de energia de cada distribuidora em R$ por kWh, homologada pela ANEEL, sem impostos, com bandeira e vigência. Para calcular a recarga."
slug: tarifa-de-energia
dataset: energy
primaryQuery: "tarifa de energia por distribuidora"
datePublished: 2026-12-21
dateModified: 2026-12-21
related:
  - /ferramentas/custo-por-km/
  - /consumo-de-carros/
---

## Quanto custa carregar em casa

Multiplique a energia que entra na bateria pela tarifa:

```
custo da recarga = kWh carregados × tarifa por kWh
```

Com 40 kWh e uma tarifa de R$ 0,80, a recarga custa R$ 32,00 antes dos
impostos. Para comparar com um carro a combustão, use a calculadora de
[custo por km](/ferramentas/custo-por-km/).

## O que está e o que não está no valor

- **Está**: a energia (TE) e o uso da rede (TUSD) da classe residencial comum,
  a B1. A coluna “Com a bandeira” soma o adicional do mês.
- **Não está**: ICMS, PIS/Cofins e iluminação pública, que mudam por estado e
  município.

O valor mais certo é o da sua conta: divida o total de energia pelos kWh do
mês. Tarifa branca e tarifa social têm outros preços.

## Fontes

- [ANEEL: tarifas das distribuidoras, dados abertos](https://dadosabertos.aneel.gov.br/dataset/tarifas-distribuidoras-energia-eletrica)
