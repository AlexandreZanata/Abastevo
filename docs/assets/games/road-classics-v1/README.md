# Road classics: art library of the games

Pieces, screens and scripts for the five classic games that are meant to replace
Fuel Flight and Fuel Run. It is a proposal: the owner approves the look before
any app code. It takes the place of the low-poly pump pack `fuel-v1`.

Open [preview.html](preview.html) in a browser to see every piece and screen. It
needs no network.

![The games page and the five games](overview.webp)

## Look

The painted boards and lettering of Brazilian truck bodies, with objects of a
roadside stop as the pieces. The audience is older drivers, so numbers are large,
nothing depends on colour alone and every action has a word.

Keep it plain: no scrolls, corner pieces or other painted ornament on borders,
covers, cards or tiles. The owner had them removed on 2026-12-29.

| Folder | Game | Ground | Pieces |
|---|---|---|---|
| [2048/](2048/) | 2048 | red `#C7301E` | enamel plates |
| [blocks/](blocks/) | Carga Certa, falling blocks | blue `#17456F` | painted crates in a truck body |
| [solitaire/](solitaire/) | Paciência, draw one | green `#0E5B3E` | own deck; the court cards are people of the road |
| [checkers/](checkers/) | Damas, Brazilian rules | mustard `#F4B223` | bottle caps on a painted board |
| [dominoes/](dominoes/) | Dominó, double six | dark wood `#14110F` | ivory tiles with a brass pin |
| [hub/](hub/) | games page | app colours | covers made of the same pieces |

Rules for new art: no fuel company, beverage or card maker; no red disc with a
star and no green and yellow uniform, because both recall fuel companies. Do not
name or imitate Tetris: the falling blocks have a 9 by 14 field, pieces of three
and four crates and their own symbols.

## Contents

- `kit/`: phone frame and colours ([kit.css](kit/kit.css),
  [kit.js](kit/kit.js)), Blender helpers
  ([studio.py](kit/studio.py)) and the page-to-PNG script
  ([shot.py](kit/shot.py)). Manrope and Source Sans 3 come from the app's own
  fonts. The lettering is TeX Gyre Bonum, under the
  [GUST Font License](kit/fonts/GUST-FONT-LICENSE.txt).
- One folder per game: `index.html` with the position as data, the sprite
  scripts, the sprites and `check.mjs`, which proves that the position, the score
  and the counters are possible and that the picture is that page.
- `screens/`: the approval pictures, 412 by 915 dp. Git ignores them; draw them
  with the command below.

## Use

Run from this folder. It needs Python with Playwright, Google Chrome, Node and
Blender 4.5; none of them is a dependency of the app.

```sh
mkdir -p screens
python3 kit/shot.py hub/index.html screens/0-pagina-jogos.png
python3 kit/shot.py 2048/index.html screens/1-2048.png
python3 kit/shot.py blocks/index.html screens/2-carga-certa.png
python3 kit/shot.py solitaire/index.html screens/3-paciencia.png
python3 kit/shot.py checkers/index.html screens/4-damas.png
python3 kit/shot.py dominoes/index.html screens/5-domino.png
node 2048/check.mjs screens/1-2048.png
for game in blocks solitaire checkers dominoes; do node $game/check.mjs; done
blender -b --factory-startup -P 2048/tiles.py -- "$PWD/2048" 2,4,8
```

Set `PYTHON` when Playwright lives in another interpreter.

The sprites are full-size PNG masters. Before they go into the app, convert them
to WebP at the size on screen, draw frames and boards with Canvas and check the
[release size limit](../../../android/release.md).
