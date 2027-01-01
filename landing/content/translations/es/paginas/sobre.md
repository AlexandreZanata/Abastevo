---
title: "Sobre abastevo: quiénes somos y de dónde vienen los datos"
headline: "Sobre abastevo"
description: "abastevo es un proyecto independiente de transparencia de precios de combustibles, sin vínculo con la ANP ni gobiernos, de código público y fuentes siempre visibles."
slug: sobre
schemaType: AboutPage
datePublished: 2026-11-21
dateModified: 2026-12-30
translationOf: /sobre/
sourceRevision: 2026-12-30
translationStatus: reviewed
reviewedBy: AI review (Claude)
reviewedAt: 2026-12-30
---

## Qué es abastevo

abastevo es un proyecto para dar visibilidad a los precios de los combustibles
en Brasil con **fuente, fecha y condición siempre a la vista**. Reúne tres
frentes:

- **Datos públicos en el navegador:** páginas de
  [precios de referencia por estado y ciudad](/es/precios/),
  [consulta de estaciones de servicio](/es/buscar/) y
  [fiscalización](/es/fiscalizacion/), generadas a partir de datos
  oficiales publicados por la ANP, el regulador brasileño del petróleo y los
  combustibles.
- **Guías y herramientas:** [guías sobre combustibles](/es/guias/) y
  [calculadoras gratuitas](/es/herramientas/) que explican cómo se forma el
  precio, cómo elegir el combustible y cuáles son tus derechos en la estación.
- **En la aplicación para Android**, consulta los precios de referencia de la
  ANP y, en una sección aparte, los precios que comparte la comunidad. Descubre
  [cómo usar la aplicación](/es/como-usar/).

## Independencia

abastevo **no está afiliado a la ANP, a Petrobras, a ningún gobierno,
distribuidora ni red de estaciones**. Usamos datos públicos que la ANP pone a
disposición de cualquier ciudadano y citamos el origen de cada número.

Ninguna estación, marca ni anunciante paga para aparecer, subir de posición u
obtener un sello de confianza. Las cuentas y la participación en la comunidad
son gratuitas. La aplicación tiene funciones de pago, y ningún pago altera la
confianza atribuida a un precio.

## De dónde vienen los datos

- **Encuesta de Precios de Combustibles de la ANP (Levantamento de Preços de
  Combustíveis):** relevamiento semanal y por muestreo hecho en parte de las
  estaciones y municipios del país. Es una referencia oficial de la semana
  encuestada, no el precio de la estación en este momento. Entiende los
  detalles en la guía
  [cómo funciona la encuesta semanal de la ANP](/es/guias/encuesta-semanal-anp/)
  y en la [metodología](/es/metodologia/).
- **Fiscalización publicada por la ANP:** registros oficiales de actas de
  infracción y multas divulgados por la agencia, presentados con la fuente y
  los límites de lo que comprueban.
- **Comunidad (en la aplicación):** observaciones enviadas por conductores, con
  fecha, hora y condición de pago. Siempre quedan separadas de la referencia
  oficial y nunca se suman a ella.

El sitio también usa datos de otros organismos públicos, de un mapa abierto y de
una empresa. El nombre de cada fuente abre la dirección original, casi siempre
en portugués.

| Fuente | Dato | Ritmo de la fuente | Página en abastevo |
| --- | --- | --- | --- |
| [ANP](https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/levantamento-de-precos-de-combustiveis-ultimas-semanas-pesquisadas) | Precios de combustibles | Semanal | [Precios](/es/precios/) |
| [ANP](https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos) | Multas aplicadas | Anual | [Fiscalización](/es/fiscalizacion/) |
| [ANP](https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos) | Registro de estaciones | Diario | [Consulta de estaciones](/es/buscar/) |
| [ANP](https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/o-programa-de-monitoramento-dos-lubrificantes-pml) | Monitoreo de aceite de motor | Según la publicación | [Aceite de motor](/es/aceite-de-motor/) |
| [Inmetro](https://www.gov.br/inmetro/pt-br/assuntos/regulamentacao/avaliacao-da-conformidade/programa-brasileiro-de-etiquetagem/tabelas-de-eficiencia-energetica/veiculos-automotivos-pbe-veicular) | Consumo de los autos | Según la publicación | [Consumo de autos](/es/consumo-de-autos/) |
| [ANEEL](https://dadosabertos.aneel.gov.br/dataset/tarifas-distribuidoras-energia-eletrica) | Tarifa de energía por distribuidora | Según la publicación | [Tarifa de electricidad](/es/tarifa-de-electricidad/) |
| [ANTT](https://anttlegis.antt.gov.br/) | Piso mínimo de flete | Según la publicación | [Piso mínimo de flete](/es/piso-minimo-de-flete/) |
| ANTT: [plazas](https://dados.antt.gov.br/dataset/praca-de-pedagio) y [tarifas](https://www.gov.br/antt/pt-br/assuntos/rodovias/concessionarias/lista-de-concessoes) | Plazas y tarifas de peajes federales | Según la publicación | [Peajes](/es/peajes/) |
| [Senatran](https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-2026) | Flota de vehículos por municipio | Mensual | Abastevo Mercado, en `/mercado/` (en portugués) |
| [IBGE](https://biblioteca.ibge.gov.br/visualizacao/livros/liv102268.pdf) | Límites de los municipios | Según la publicación | Mapa de Abastevo Mercado, en `/mercado/` (en portugués) |
| [OpenStreetMap](https://www.openstreetmap.org/copyright) | Rutas, puntos y precios de peaje | Mapa abierto: la página muestra la fecha de la copia | [Peajes](/es/peajes/) |
| Sem Parar: [free flow](https://github.com/Sem-Parar/SEM-PARAR-FREE-FLOW) y [ayuda en las rutas](https://github.com/Sem-Parar/SEM-PARAR-GUINCHO) | Concesionarias y teléfonos de ayuda | Según la publicación | [Free flow](/es/peaje-free-flow/) y [teléfonos de las rutas](/es/telefonos-de-rutas/) |
: Principales fuentes, el ritmo con que publica cada una y la página que usa el dato

La ANP, la ANEEL y la ANTT son las agencias nacionales que regulan petróleo y
combustibles, energía eléctrica y transporte terrestre. El Inmetro es el
instituto de metrología, la Senatran es la secretaría de tránsito y el IBGE es
el instituto de geografía y estadística.

OpenStreetMap y Sem Parar no son organismos públicos. OpenStreetMap es un mapa
hecho por voluntarios, con la licencia ODbL. Sem Parar es una empresa y publica
estos datos con la licencia CC BY 4.0, que pide el crédito.

Otras fuentes se citan en la página que las usa.

## Equipo abastevo

Las guías, las herramientas y las páginas de este sitio las escribe y revisa el
**Equipo abastevo**, que firma los textos colectivamente. Las versiones en
inglés y en español son traducciones hechas y revisadas con inteligencia
artificial. Las reglas que seguimos para citar fuentes, mostrar fechas,
traducir y corregir errores están en la
[política editorial](/es/politica-editorial/).

## Código público

El código fuente del proyecto está publicado en el
[repositorio de abastevo en GitHub](https://github.com/AlexandreZanata/abastevo),
bajo la licencia de atribución visible Abastevo (Abastevo Visible Attribution
License): cualquier persona puede estudiarlo, auditarlo, reutilizarlo y
proponer mejoras, manteniendo visible el crédito al proyecto original. Las
personas que ayudan de forma continua aparecen en la página de
[colaboradores](/contribuidores/) (en portugués).

## Privacidad

Consultar precios no exige cuenta ni ubicación, y este sitio no usa cookies ni
rastreadores de terceros. Los detalles están en la
[política de privacidad](/es/privacidad/).

## Contacto

Las dudas, las sugerencias y los pedidos de corrección se reciben en los
[issues del proyecto en GitHub](https://github.com/AlexandreZanata/abastevo/issues).
Para informar una falla de seguridad, usa los
[avisos de seguridad del repositorio](https://github.com/AlexandreZanata/abastevo/security/advisories).
