# Play Store listing — Abastevo

> The earlier draft described a no-account, no-backend app and must not be used. **Readiness:** [docs/store/play-readiness.md](play-readiness.md) · **Graphics:** [docs/store/](README.md) · **Privacy:** [abastevo.com.br/privacidade](https://abastevo.com.br/privacidade/)

The Google Play metadata policy forbids ranking/price/promotion claims ("melhor",
"nº 1", "grátis", "novo"), calls to action and keyword lists in the title, short
description and graphics. Apps showing government data must cite the source and
state that they do not represent a government body. Keep both when editing.

## Store metadata

| Field | Value |
|-------|-------|
| **App name** | pt-BR: Abastevo: Preço Combustível · en-US: Abastevo: Brazil Fuel Prices. The launcher name stays Abastevo |
| **Package name** | `com.abastevo` (Google Play production package; `com.anpfuel.app` stays for GitHub APK staging) |
| **Default language** | Português (Brasil) — `pt-BR`; translation: English (United States) |
| **Category** | Auto & Vehicles. Tags: the fuel, car and map navigation tags the Console offers for it |
| **Website** | https://abastevo.com.br |
| **Contact email** | To be supplied by the owner (required by Play; never invent one) |
| **Privacy policy URL** | https://abastevo.com.br/privacidade/ |
| **Account deletion URL** | https://abastevo.com.br/excluir-conta/ |
| **Ads** | No |
| **In-app purchases** | Optional Premium subscription where available through Google Play |
| **Government app** | No — independent app that uses public ANP data |
| **Min / target Android** | API 26 (Android 8.0) / API 36 (Android 16) |

Data safety, content rating and other App content answers:
[readiness §2 and §5](play-readiness.md#2-app-content-declarations-play-console--policy--app-content).

---

## Português (Brasil) — padrão

### Nome do app (máx. 30)

```
Abastevo: Preço Combustível
```

### Descrição curta (máx. 80)

<!-- begin:short-description-pt -->
Preços de gasolina, etanol e diesel nos postos da sua cidade, com mapa e rota.
<!-- end:short-description-pt -->

### Descrição completa (máx. 4000)

<!-- begin:full-description-pt -->
Onde a gasolina custa menos na sua cidade? O Abastevo mostra o preço do combustível posto a posto e a diferença, em reais, entre o menor preço pesquisado e a média da cidade. Não é preciso criar conta para consultar.

ETANOL OU GASOLINA?
Veja quanto o preço do etanol (álcool) representa do preço da gasolina na sua cidade, com a referência de 70% para carro flex.

O QUE VOCÊ ENCONTRA
• Diferença em reais para 50 litros entre o menor preço pesquisado e a média da cidade
• Médias semanais de gasolina, etanol, diesel, GNV e GLP por município, com a semana de referência da pesquisa
• Lista de postos com preço, bandeira e endereço, do menor para o maior preço
• Mapa de postos e pontos de recarga, com rota até o posto; baixe o mapa da sua região para usar sem internet
• Estimativa para encher o tanque com base na capacidade do veículo e no preço por litro
• Aviso opcional no celular quando o preço do combustível que você acompanha cair
• Histórico para comparar os preços semana a semana
• Semanas da pesquisa salvas no aparelho para consultar offline
• Comunidade: compartilhe o preço que você viu no posto, com foto opcional, e ajude outros motoristas
• Fórum Abastevo com guias e discussões sobre combustíveis, eletromobilidade e trânsito

UM CARRO OU MAIS DE UM?
O primeiro veículo está incluído. Para quem alterna entre o carro e a moto ou divide os gastos da família, o Premium opcional permite cadastrar até três veículos no aparelho. Consulte a disponibilidade e as condições em Perfil › Premium. A assinatura é gerenciada pela Google Play.

SUA CONTA
Use a conta para compartilhar preços e participar do fórum. Guarde sua chave em um lugar seguro. Se você já tem uma conta, entre com a chave existente antes de vincular outra forma de acesso.

DE ONDE VÊM OS DADOS
Os preços médios e por posto vêm do Levantamento de Preços de Combustíveis publicado pela ANP — Agência Nacional do Petróleo, Gás Natural e Biocombustíveis: https://www.gov.br/anp/pt-br
A pesquisa é semanal e feita por amostragem: não inclui todos os postos e não é o preço em tempo real na bomba. Os preços enviados pela comunidade aparecem identificados separadamente dos dados da ANP.

IMPORTANTE
• O Abastevo é um aplicativo independente. Não é afiliado à ANP e não representa nenhum órgão do governo.
• Confira sempre o preço no posto antes de abastecer.

PRIVACIDADE E CONTA
• Política de Privacidade: https://abastevo.com.br/privacidade/
• Termos de Uso: https://abastevo.com.br/termos/
• Excluir conta e dados: no app (Perfil › Gerenciar conta) ou em https://abastevo.com.br/excluir-conta/
<!-- end:full-description-pt -->

---

## English (United States)

### App name (max 30)

```
Abastevo: Brazil Fuel Prices
```

### Short description (max 80)

<!-- begin:short-description-en -->
Gasoline, ethanol and diesel prices at stations across Brazilian cities.
<!-- end:short-description-en -->

### Full description (max 4000)

<!-- begin:full-description-en -->
Where does fuel cost less in your Brazilian city? Abastevo shows prices station by station and the difference, in reais, between the lowest surveyed price and the city average. You can browse prices without an account.

ETHANOL OR GASOLINE?
See how the price of ethanol compares with gasoline in your city, against the 70% reference for flex-fuel cars.

WHAT YOU GET
• The difference in reais for 50 liters between the lowest surveyed price and the city average
• Weekly average prices for gasoline, ethanol, diesel, CNG and LPG by municipality, with the survey reference week
• Station list with price, brand and address, sorted from the lowest price
• Map of fuel stations and EV chargers with directions; download your region's map to use it offline
• Full tank estimates based on tank capacity and price per liter
• Optional on-device alert when the price of the fuel you follow drops
• Price history to compare week by week
• Survey weeks saved on your phone for offline use
• Community: share the price you saw at the pump, with an optional photo, to help other drivers
• Abastevo Forum with guides and discussions about fuel, e-mobility and traffic

ONE VEHICLE OR MORE?
Your first vehicle is included. If you switch between a car and a motorcycle or share family expenses, optional Premium lets you register up to three vehicles on your device. Check availability and terms under Profile › Premium. Google Play manages the subscription.

YOUR ACCOUNT
Use an account to share prices and take part in the forum. Keep your account key safe. If you already have an account, use your existing key before linking another sign-in method.

WHERE THE DATA COMES FROM
Average and per-station prices come from the fuel price survey published by ANP — Brazil's National Agency of Petroleum, Natural Gas and Biofuels: https://www.gov.br/anp/pt-br
The survey is weekly and sample-based: it does not cover every station and is not a real-time pump price. Community prices are labeled separately from ANP data.

IMPORTANT
• Abastevo is an independent app. It is not affiliated with ANP and does not represent any government body.
• Always check the price at the station before refueling.

PRIVACY AND ACCOUNT
• Privacy policy: https://abastevo.com.br/privacidade/
• Terms of use: https://abastevo.com.br/termos/
• Delete your account and data: in the app (Profile › Manage account) or at https://abastevo.com.br/excluir-conta/
<!-- end:full-description-en -->

---

## Graphics

Use the [photographic kit](README.md#photographic-kit-for-portuguese-brazil) for pt-BR. Its [source](cards/play-pt-BR.json) includes the alt text and display order. Upload it only once the released app shows the same screens. The older [exports](listing-assets/) are the reference for the icon only.

| Play Console field | File(s) |
|---|---|
| App icon (512 × 512) | `icon-512.png` |
| Feature graphic (1024 × 500) | `feature-graphic-1024x500.png` |
| Phone screenshots (8) | `phone/01…08-*.png` (1080 × 1920) |
| 7-inch tablet screenshots (6) | `tablet-7in/01…06-*.png` (1080 × 1920) |
| 10-inch tablet screenshots (6) | `tablet-10in/01…06-*.png` (1440 × 2560) |

The pt-BR alt text for the phone and tablet screenshots is in `pt-BR.json`, written by the
renderer next to the images.

## Listing experiments (ready to run)

Play Console › Grow users › Store listing experiments › Create. One
experiment at a time, default listing (pt-BR), 50 % of visitors on the
variant, metric "Retained first-time installers", 90 % confidence, at least
7 days. Variants obey the metadata rules above. Apply a winner by copying it
into this file and the listing in the same change.

1. **Short description.** Control: the current text. Variant A (76 chars):
   `Compare o preço do combustível posto a posto na sua cidade, com mapa e rota.`
   Variant B (74 chars):
   `Gasolina, etanol e diesel: compare os postos da sua cidade e trace a rota.`
2. **First screenshot.** Control: the kit order (1 "Abasteça onde custa
   menos"). Variant: card 2 ("Do menor para o maior preço") first, then 1,
   3–8. Run it only after the kit is uploaded (see Graphics).

## Release notes template (pt-BR)

```
A tela inicial agora mostra a diferença em reais entre o menor preço da cidade e a média, e compara o etanol com a gasolina. O botão abre a lista de postos a partir do menor preço.
```
