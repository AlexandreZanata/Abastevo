---
title: "Calculadora de frete: piso mínimo e pedágio"
headline: "Calculadora de frete"
description: "Calcule o piso mínimo de frete da ANTT entre duas cidades, com pedágio por eixo, retorno vazio, alto desempenho e o custo do diesel, e imprima o resultado."
summary: "Piso mínimo da ANTT mais o pedágio do trajeto, por tipo de carga e número de eixos."
slug: calculadora-de-frete
primaryQuery: "calculadora de frete ANTT"
datePublished: 2026-12-21
dateModified: 2026-12-21
related:
  - /piso-minimo-de-frete/
  - /pedagios/
  - /guias/diesel-s10-ou-s500/
  - /guias/como-economizar-combustivel/
---

## Como o cálculo funciona

O piso mínimo é o menor valor que a lei permite pagar por um frete de carga
lotação. A conta usa dois coeficientes da ANTT, que mudam com o tipo de carga e
o número de eixos:

```
piso mínimo = distância × CCD + CC
total = piso mínimo + pedágios
```

- **CCD**: custo de deslocamento, em reais por quilômetro.
- **CC**: custo de carga e descarga, em reais.
- **Pedágios**: valor por eixo de cada praça da rota, vezes o número de eixos.

Com **retorno vazio obrigatório**, entra também 92% do CCD vezes a distância de
volta. Os coeficientes em vigor estão na página do
[piso mínimo de frete](/piso-minimo-de-frete/).

## Exemplo resolvido

Carga geral, caminhão completo de 5 eixos, 408 km, com os coeficientes da
Portaria SUROC nº 22/2026:

1. Deslocamento: 408 × 6,8284 = R$ 2.785,99.
2. Carga e descarga: R$ 657,56.
3. Piso mínimo: 2.785,99 + 657,56 = R$ 3.443,55.
4. Some os pedágios da rota para chegar ao valor a negociar.

## O que não está no piso

- **Lucro, impostos, taxas e administração** são negociados à parte.
- **Diesel** já faz parte dos coeficientes. O campo é só para você ver quanto
  do frete vai para o tanque.
- **Pedágio** não faz parte do piso, mas precisa ser pago por fora. Por isso
  ele aparece somado e separado.

## Limites da estimativa

- A distância entre cidades é medida de centro a centro. Para o endereço exato,
  escolha “Digitar a distância”.
- Pedágio sem preço publicado fica fora da soma, com aviso.
- O resultado ajuda a negociar e não é parecer jurídico. Em caso de dúvida,
  confira a [resolução na ANTT](https://anttlegis.antt.gov.br/).
