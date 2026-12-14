# Play Store listing — Abastevo

> The earlier draft described a no-account, no-backend app and must not be used. **Readiness:** [docs/store/play-readiness.md](play-readiness.md) · **Graphics:** [docs/store/](README.md) · **Privacy:** [abastevo.com.br/privacidade](https://abastevo.com.br/privacidade/)

The Google Play metadata policy forbids ranking/price/promotion claims ("melhor",
"nº 1", "grátis", "novo"), calls to action and keyword lists in the title, short
description and graphics. Apps showing government data must cite the source and
state that they do not represent a government body. Keep both when editing.

## Store metadata

| Field | Value |
|-------|-------|
| **App name** | Abastevo |
| **Package name** | `com.abastevo` (Google Play production package; `com.anpfuel.app` stays for GitHub APK staging) |
| **Default language** | Português (Brasil) — `pt-BR`; translation: English (United States) |
| **Category** | Auto & Vehicles (to confirm) |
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
Abastevo
```

### Descrição curta (máx. 80)

<!-- begin:short-description-pt -->
Compare preços de combustíveis por posto e estime o custo do tanque.
<!-- end:short-description-pt -->

### Descrição completa (máx. 4000)

<!-- begin:full-description-pt -->
Onde vale a pena abastecer hoje? Escolha sua cidade, compare os preços dos postos pesquisados e veja quanto custa encher o tanque do seu veículo. Você pode consultar os preços sem criar uma conta.

O QUE VOCÊ ENCONTRA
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
Abastevo
```

### Short description (max 80)

<!-- begin:short-description-en -->
Compare fuel prices by station in Brazil and estimate the cost of a full tank.
<!-- end:short-description-en -->

### Full description (max 4000)

<!-- begin:full-description-en -->
Where should you fill up? Choose a Brazilian city, compare prices at surveyed stations and estimate the cost of filling your tank. You can browse prices without an account.

WHAT YOU GET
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

Use the [photographic phone kit](README.md#photographic-phone-kit-for-portuguese-brazil) for pt-BR. Its [source](cards/play-pt-BR.json) includes the alt text and display order. The older [exports](listing-assets/) below are the reference for the icon and tablets.

| Play Console field | File(s) |
|---|---|
| App icon (512 × 512) | `icon-512.png` |
| Feature graphic (1024 × 500) | `feature-graphic-1024x500.png` |
| Phone screenshots (8) | `phone/01…08-*.png` (1080 × 1920) |
| 7-inch tablet screenshots (6) | `tablet-7in/01…06-*.png` (1080 × 1920) |
| 10-inch tablet screenshots (6) | `tablet-10in/01…06-*.png` (1440 × 2560) |

Suggested alt text (≤ 140 characters each, pt-BR), in phone order:

1. Médias semanais da ANP para gasolina, etanol e diesel em Sorriso, MT.
2. Mapa offline de São Paulo com postos de combustível.
3. Lista de postos de São Paulo ordenada do menor preço da gasolina.
4. Custo estimado para encher o tanque de 50 litros em Sorriso, MT.
5. Comunidade: compartilhar preços vistos no posto com a cidade.
6. Fórum Abastevo com artigos sobre a pesquisa da ANP e etanol ou gasolina.
7. Histórico semanal do preço da gasolina comum em Sorriso, MT.
8. Semanas da pesquisa da ANP baixadas para consulta offline.

## Release notes template (pt-BR)

```
Acesse os preços da sua cidade direto pela apresentação inicial. Agora ficou mais fácil entrar com o Google, recuperar a chave pelo e-mail verificado e consultar os benefícios do Premium.
```
