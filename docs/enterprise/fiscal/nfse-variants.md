# DPS preview outside the ordinary scenario

The [ordinary preview](nfse-preview.md) covers a company in Sorriso that buys a
service without discount or withholding. These rules add four cases to the same
private route. **Preview only.** The result is an unsigned layout 1.02 document
marked SEM VALOR FISCAL. No variant can be signed, numbered, kept or sent.

## Rules

- **B-BR-FIS-264 / BUC-FIS-264 — One versioned profile.** The profile
  `DOMESTIC_SIMPLES_SERVICE_V1` travels with the `variant` object and neither
  exists without the other. The object always has its three fields. An empty
  text or a zero states that the case does not apply. Refuse a variant that
  changes nothing, so each service has one representation. Provider, provider
  city, place of the service, regime, period, RTC window and every guard stay as
  in the ordinary preview. The signer, the private journal and the worker take
  another type and refuse this profile. The ordinary bytes are pinned by digest.
- **B-BR-FIS-265 / BUC-FIS-265 — Buyer with CPF.** An invented CPF with valid
  check digits replaces the CNPJ, never both. Name, address and postal code stay
  required. The person is the recipient. `indFinal` stays 0, because the schema
  ties it to the personal use of LC 214/2025, art. 57, not to any individual.
- **B-BR-FIS-266 / BUC-FIS-266 — Buyer in another city.** The IBGE code must
  exist in the [municipality table](../../../backend/internal/platform/municipalities/municipalities.go)
  of this repository. Nothing checks the postal code against it. The place of the
  service stays Sorriso. Refuse the subitems 4.22, 4.23, 5.09, 15.01, 15.09 and
  17.05, whose ISS place follows the buyer. The operator still supplies `cIndOp`,
  which the authority compares with the buyer's city.
- **B-BR-FIS-267 / BUC-FIS-267 — ISS withheld by the buyer.** Only a company in
  the city of incidence may withhold, here Sorriso. Refuse a person and a buyer
  elsewhere. The operator declares the effective ISS rate from 0.01% to 5%. The
  DPS carries `tpRetISSQN` 2 and `pAliq`. Never derive the rate, suggest it or
  decide that a withholding applies.
- **B-BR-FIS-268 / BUC-FIS-268 — Unconditional discount.** It is at least one
  centavo and below the recorded amount, which stays in `vServ`. The ISS base is
  the recorded amount less the discount. The panel shows this subtraction and no
  ISS amount or net value, because the DPS has none and their rounding was not
  confirmed. The discount does not change the ledger entry.

## Contract

The request keeps its 31 fields and adds one optional object. The response keeps
its 15 fields, and `amount_centavos` stays the recorded amount.

| Field | Rule |
|---|---|
| `profile` | `DOMESTIC_SIMPLES_SERVICE_V1`, only with `variant`. |
| `buyer_cnpj` | Empty when `buyer_cpf` is present, otherwise the invented CNPJ. |
| `buyer_city` | Any listed IBGE code. |
| `variant.buyer_cpf` | Eleven digits or empty. |
| `variant.iss_withheld_basis_points` | 0, or 1 to 500 in hundredths of one percent. |
| `variant.unconditional_discount_centavos` | 0, or 1 up to the recorded amount less one centavo. |

A missing, null, repeated or additional field returns 400. A contradiction
returns 422 without repeating the value. The CPF is personal data. Never log it
or place it in a URL.

## Agreement with the tax engine

The tests read the values back from the XML and give them to the
[calculation engine](tax-calculation.md). The base and the net value agree in
both rounding modes. The engine refuses a Simples service, so the comparison uses
its ordinary service formula and proves arithmetic only. Another test derives the
ISS share of a Simples company from the bands in the shared vectors. It gives
1.92% just above BRL 180,000 of revenue, so the preview has no floor at 2%.

## Sources

Read on 2026-12-29.

| Point | Source |
|---|---|
| Place of incidence | [LC 116/2003](https://www2.camara.leg.br/legin/fed/leicom/2003/leicomplementar-116-31-julho-2003-492028-normaatualizada-pl.html), art. 3, XX and XXIII to XXV. |
| Who may withhold, cap | The same act, art. 6 §2, which names legal entities, and art. 8, 5%. |
| Withholding from a Simples company | [LC 123/2006](https://www2.camara.leg.br/legin/fed/leicom/2006/leicomplementar-123-14-dezembro-2006-548099-normaatualizada-pl.html), art. 21 §4. The document states the effective rate of the month before the service. The first month uses 2%. |
| Buyer and withholding | [National FAQ](https://www.gov.br/nfse/pt-br/canais_atendimento/perguntas-frequentes), version 1.5 of 2026-11-23, items 7.1 and 7.9 (E0031). |
| Address of a person | The same page, item 4.7. |
| Buyer's city and `cIndOp` | The same page, item 31.3. |
| Fields and order | Restricted XSD 1.02, pinned in the [integration notes](nfse-integration.md#official-inputs-checked-on-2026-12-28). |

**UNCONFIRMED.**

- The restricted Annex I workbook was not opened for these variants. Its rule for
  `pAliq` in a Simples withholding and any minimum rate remain to be checked. The
  schema note says that the system supplies the rate of a participating city.
- The law of Sorriso that names the withholding buyers was not found.
- The rounding of the withheld amount has no source here.

## Checks

```sh
cd backend
go test -count=1 ./internal/modules/fiscalissuance/domain/dps
NFSE_XSD_ZIP="$NFSE_XSD_ZIP" go test -count=1 -run 'Variant|Frozen|Withheld' ./internal/modules/fiscalissuance/adapters/nfse
```

The private route test uses a disposable PostGIS database and checks permission,
company isolation, refusals and that nothing is kept. The [Java check](nfse-signing.md)
verifies signatures, so it does not apply to a document that cannot be signed.
