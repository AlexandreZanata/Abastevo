# Reporting prices and finding other contributors

Open **Comunidade → Colaborar com preço**. When coming from a station on the
map, use **Informar preço** to keep that station selected.

The flow has three steps, shown by the bar at the top: **Posto**, **Foto** and
**Conferir**.

![The three steps: choose the station, take the photo and check the prices](steps.png)

## 1. Choose the station

- With location on, the station where you are comes first, in the outlined
  card. Check the name and the address, then tap **Fotografar preços**. A
  precise foreground fix can change this suggestion until you choose a station
  yourself or open the camera.
- **Outros postos** lists the city, nearest first. Tap one to select it. The
  distance is a straight line from your position to the station pin, and
  stations beyond the ten nearest show none.
- When more than one station could be the right one, **Perto de você** lists
  them with city and state and nothing is selected. Choose by the address,
  especially around city borders.
- **Buscar posto pelo nome** works without GPS. Type at least two characters.
  Closing the search keeps a station you selected. **Usar minha localização**
  brings the suggestion back.
- The pill at the top changes the city. The information button in the card shows
  the registered company name and CNPJ.
- Coming from a station on the map, only that station is shown. **Trocar posto**
  opens the list.

## 2. Take the photo

1. Stop safely and allow the camera when prompted. Include fuel names and the
   full price column. Keep people and licence plates outside the frame. Hold the
   camera steady while automatic zoom settles.
2. Green corners mark the board that was found. The lightning button turns the
   flashlight on. Tap the station name to choose another one.
3. If you return after several minutes, tap the shutter normally. An expiring
   in-app authorization is refreshed before capture. If the connection fails,
   retry in the preview. When the phone uses an external camera, its capture
   window depends on the server version.

## 3. Check the prices

1. Tap a row to correct its price. While a row is being edited, its pencil
   becomes a button that removes the fuel.
2. **Qual combustível é este?** appears for a price read without a name. Tap one
   of the likely fuels or **Outro** for the full list. The order comes from the
   other prices on the board and is only a shortcut. Nothing is assigned until
   you tap.
3. **Ampliar** opens the photo to zoom, crop to the frame or read it again. The
   frame is upright for an upright photo.
   **Nova foto** returns to the camera. **Adicionar combustível** adds a missing
   price.
4. Check whether the board shows a club, app or payment restriction. Only report
   the ordinary price available to everyone in this flow. Confirm it above the
   send button when warned.
5. Send. Empty fields and prices without a name are omitted. A value that is not
   a price is marked in its row and has to be corrected first. Check **Minhas
   contribuições** for the pending submissions on this device.

After taking a photo, changing the station requires discarding that draft.
Cancel to keep the photo and prices.

## Rankings and profile

Open **Comunidade → Ranking de contribuições**. Switch between **Cidade**,
**Estado** and **Brasil**. The station's location determines the area. The list
shows up to 20 contributors. Each visible, validated fuel price counts once.
Queued or rejected submissions do not count. Tap a public alias to see the
national total, which may exceed the local total.

| City ranking | National total | Photo preview |
| --- | --- | --- |
| ![City leaderboard with fictitious aliases](ranking.png) | ![Public driver profile](profile.png) | ![Confirmation before publishing the entire image](preview.png) |

Use **Meu perfil público** to choose a photo. The app previews the optimized
image before publishing it. Anyone can view the whole photo, including areas
outside a circular thumbnail. Avoid personal details. Cancel to keep your current
photo. You can replace or remove a published image.

The three steps come from the running app on an emulator with a local API,
fictional stations and a drawn price board in front of the camera. The other
screenshots use fictional contributors and photos. No sample was published. The
[website captures](../../assets/app-tutorial/README.md) show every step. See the [location rule](../../product/device-location.md),
[OCR framing](../ocr-live-framing.md) and [profile rules](../../product/community/public-drivers.md).
