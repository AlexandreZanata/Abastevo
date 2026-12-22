---
title: "Calculadora de flete en Brasil: piso y peaje"
headline: "Calculadora de flete"
description: "Calcula el piso mínimo de flete de la ANTT entre dos ciudades de Brasil, con peaje por eje, retorno vacío, alto desempeño y costo del diésel, e imprímelo."
summary: "Piso mínimo de la ANTT más el peaje del trayecto, por tipo de carga y cantidad de ejes."
slug: calculadora-de-flete
primaryQuery: "calculadora de flete Brasil"
datePublished: 2026-12-21
dateModified: 2026-12-21
translationOf: /ferramentas/calculadora-de-frete/
sourceRevision: 2026-12-21
translationStatus: reviewed
reviewedBy: AI review (Claude)
reviewedAt: 2026-12-21
related:
  - /es/piso-minimo-de-flete/
  - /es/peajes/
  - /es/guias/diesel-s10-o-s500/
  - /es/guias/ahorrar-combustible/
---

## Cómo funciona el cálculo

El piso mínimo es el menor valor que la ley permite pagar por un flete de carga
completa. La cuenta usa dos coeficientes de la ANTT, que cambian con el tipo de
carga y la cantidad de ejes:

```
piso mínimo = distancia × CCD + CC
total = piso mínimo + peajes
```

- **CCD**: costo de desplazamiento, en reales por kilómetro.
- **CC**: costo de carga y descarga, en reales.
- **Peajes**: valor por eje de cada plaza de la ruta, por la cantidad de ejes.

Con **retorno vacío obligatorio**, entra también el 92% del CCD por la distancia
de vuelta. Los coeficientes vigentes están en la página del
[piso mínimo de flete](/es/piso-minimo-de-flete/).

## Ejemplo resuelto

Carga general, camión completo de 5 ejes, 408 km, con los coeficientes de la
Portaria SUROC 22/2026:

1. Desplazamiento: 408 × 6,8284 = R$ 2.785,99.
2. Carga y descarga: R$ 657,56.
3. Piso mínimo: 2.785,99 + 657,56 = R$ 3.443,55.
4. Suma los peajes de la ruta para llegar al valor a negociar.

## Qué no está en el piso

- **Ganancia, impuestos, tasas y administración** se negocian aparte.
- **Diésel** ya forma parte de los coeficientes. El campo solo muestra cuánto del
  flete va al tanque.
- **Peaje** no forma parte del piso, pero debe pagarse aparte. Por eso aparece
  sumado y separado.

## Límites de la estimación

- La distancia entre ciudades se mide de centro a centro. Para la dirección
  exacta, elige “Escribir la distancia”.
- Un peaje sin precio publicado queda fuera de la suma, con aviso.
- El resultado ayuda a negociar y no es un dictamen legal. En caso de duda,
  consulta la [resolución en la ANTT](https://anttlegis.antt.gov.br/) (en portugués).
