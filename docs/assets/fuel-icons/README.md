# Fuel icons

The flat fuel icons of the Android and iPhone apps. They are drawn in code, not
generated or traced: [build-app-icons.py](../../../scripts/assets/build-app-icons.py)
holds every shape and writes the SVG here, the Android vector drawable and the
iPhone image set.

```sh
python3 scripts/assets/build-app-icons.py          # write every copy
python3 scripts/assets/build-app-icons.py --check  # fail when a copy differs
```

## Rules

- One 48 x 48 grid, one colour per icon, white details, only paths: no text,
  gradient, shadow, mask or embedded image.
- Every fuel sold at a pump uses the same pump. Its symbol is centred on the same
  point and never touches the edge. Cooking gas is a cylinder.
- The app shows the icons between 18 and 44 dp. Check a new symbol at 20 dp.
- One colour per fuel, with at least 3:1 on a white and on a dark (`#1A1B1E`) card,
  so both themes use the same file.
- The icon is not a label: write the name of the fuel beside it.
- No brand marks and no colours tied to a distributor.

| Fuel | Symbol | Colour |
|---|---|---|
| Regular gasoline | Drop | `#E8590C` |
| Gasoline with additives | Drop with a spark | `#B97900` |
| Podium gasoline | Crown | `#CB1D62` |
| Ethanol | Leaf | `#1B8A3B` |
| Diesel S10 | Lorry from the front | `#7143EA` |
| Diesel S500 | Tractor from the side | `#1565D8` |
| Natural gas for vehicles | Flame | `#00838F` |
| Cooking gas, 13 kg | Cylinder with a flame | `#D92D20` |

## Earlier artwork

`sources/` and `transparent/` keep the raster icons used until December 2026. The
app does not ship them. `scripts/assets/build-fuel-game-assets.py` still reads
`transparent/`, and
[the provenance file](ic_fuel_gasoline_premium_grade.provenance.json) describes the
old podium icon.
