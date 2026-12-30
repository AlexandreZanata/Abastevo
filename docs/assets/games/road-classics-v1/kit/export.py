#!/usr/bin/env python3
"""Pictures of the apps, made from the pages and masters of this library: res/drawable-nodpi/game_*.webp, 3 pixels per unit.
Both apps use the same files. Run from the library folder: python3 kit/export.py [name...]"""
import io, pathlib, sys
from PIL import Image
from playwright.sync_api import sync_playwright

LIB = pathlib.Path(__file__).resolve().parents[1]
OUT = LIB.parents[3] / 'app/src/main/res/drawable-nodpi'
CLEAR = '.table::after{display:none!important}html,body,.table,.card .a{background:none!important}'
T = 173  # the table starts below the status bar, the top bar and the score
# name: (page, what leaves the picture, x, y, width, height), y from the top of the table
BAKES = {
    '2048_tray': ('2048', '.name,.t', 0, 157, 412, 440),
    'cargo_truck': ('blocks', '.sign,.tailtxt,.well>*:not([src*=floor]):not(.in)', 0, 0, 412, 634),
    'solitaire_tray': ('solitaire', '.name,.tray>*:not(.rail)', 0, 145, 412, 489),
    # The shadow at the right runs out inside the picture, because the screen of a tablet goes on there.
    'checkers_board': ('checkers', '.table{mask:linear-gradient(90deg,#000 404px,#0000 411px)}.name,.won,.cap,.marks', 0, 112, 412, 444),
    'domino_rack': ('dominoes', '.foe,.say,.free,.ring,.gold,.table>.d:not([src*=tray])', 0, 430, 412, 196),
    'domino_lip': ('dominoes', '.foe,.say,.free,.ring,.bed,.table>.d:not([src*=lip]):not([style*=linear])', 0, 430, 412, 196),
}
# name: (master, width in units)
SPRITES = {**{f'2048_{2 ** n}': (f'2048/t{2 ** n}.png', 99) for n in range(1, 12)},
           **{f'cargo_{k.lower()}': (f'blocks/sprites/crate_{k}.png', 35) for k in 'I3 L3 I4 O4 L4 J4 T4 S4 Z4'.split()},
           **{f'solitaire_slot_{s}': (f'solitaire/slot-{s}.png', 91) for s in 'shdc'},
           'checkers_red': ('checkers/red.png', 48), 'checkers_red_king': ('checkers/redK.png', 48),
           'checkers_cream': ('checkers/cream.png', 48), 'checkers_cream_king': ('checkers/creamK.png', 48),
           'domino_tile_v': ('dominoes/tile_v.png', 99.4), 'domino_tile_h': ('dominoes/tile_h.png', 102.3), 'domino_back': ('dominoes/back.png', 52),
           'domino_shadow_v': ('dominoes/shadow_v.png', 66), 'domino_shadow_h': ('dominoes/shadow_h.png', 102.3), 'domino_pip': ('dominoes/pip.png', 16.2)}
COVERS = ['2048', 'cargo', 'solitaire', 'checkers', 'domino']
RANKS, SUITS = 'A 2 3 4 5 6 7 8 9 10 J Q K'.split(), 'shdc'
CELL = (64, 96)  # a card of 52 x 81.9 stands at 6, 4; the rest is its shadow
DECK = '''<!doctype html><base href="%s/"><link rel="stylesheet" href="../kit/kit.css"><link rel="stylesheet" href="deck.css"><style>html,body{width:auto;height:auto;background:none;display:block;overflow:visible}.card{width:52px;height:81.9px}</style><body><script src="deck.js"></script><script>
document.body.innerHTML = Deck.defs + %s</script>'''


def save(name, picture, quality=88):
    path = OUT / f'game_{name}.webp'
    picture.save(path, quality=quality, alpha_quality=92, method=6)
    print(f'{path.stat().st_size:>8} {picture.width}x{picture.height} {path.name}')


def main(only):
    wanted = lambda name: not only or any(name.startswith(o) for o in only)
    OUT.mkdir(parents=True, exist_ok=True)
    for name, (master, width) in SPRITES.items():
        if wanted(name):
            picture = Image.open(LIB / master).convert('RGBA')
            w = round(width * 3)
            save(name, picture.resize((w, round(picture.height * w / picture.width)), Image.LANCZOS))
    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path='/usr/bin/google-chrome', args=['--allow-file-access-from-files', '--force-color-profile=srgb'])

        def shot(page, **clip):
            page.evaluate('document.fonts.ready')
            page.wait_for_timeout(300)
            return Image.open(io.BytesIO(page.screenshot(omit_background=True, clip=clip))).convert('RGBA')

        def open_page(folder, css, scale=3):
            page = browser.new_page(viewport={'width': 412, 'height': 915}, device_scale_factor=scale)
            page.goto((LIB / folder / 'index.html').as_uri())
            page.add_style_tag(content=css)
            return page

        for name, (folder, hidden, x, y, w, h) in BAKES.items():
            if wanted(name):
                save(name, shot(open_page(folder, CLEAR + hidden + '{visibility:hidden!important}'), x=x, y=T + y, width=w, height=h), 84)
        if wanted('domino_wood'):
            save('domino_wood', shot(open_page('dominoes', '.table>*{visibility:hidden!important}', 2), x=0, y=T, width=412, height=626).convert('RGB'), 78)
        page = open_page('hub', CLEAR + '.card,.hero,.page{background:none!important;box-shadow:none!important}h4,.f,.hero .art>div:first-child{visibility:hidden!important}')
        if wanted('hero_2048'):
            b = page.query_selector('.hero .art').bounding_box()
            save('hero_2048', shot(page, x=b['x'], y=b['y'], width=b['width'], height=b['height']))
        for box, name in zip(page.query_selector_all('.card .a'), COVERS):
            if wanted('cover_' + name):
                b = box.bounding_box()
                save('cover_' + name, shot(page, x=b['x'], y=b['y'], width=b['width'], height=b['height']))
        faces = '+'.join(f"'<div class=\"card\" style=\"left:{c * CELL[0] + 6}px;top:{r * CELL[1] + 4}px\">'+Deck.face('{RANKS[c]}{SUITS[r]}')+'</div>'" for r in range(4) for c in range(13))
        back = "'<div class=\"card\" style=\"left:6px;top:4px\">'+Deck.back()+'</div>'"
        for name, cards, w, h in (('solitaire_cards', faces, 13, 4), ('solitaire_back', back, 1, 1)):
            if wanted(name):
                page = browser.new_page(viewport={'width': w * CELL[0], 'height': h * CELL[1]}, device_scale_factor=3)
                work = LIB / 'solitaire/tmp'
                work.mkdir(exist_ok=True)
                (work / 'deck.html').write_text(DECK % ((LIB / 'solitaire').as_uri(), cards))
                page.goto((work / 'deck.html').as_uri())
                save(name, shot(page, x=0, y=0, width=w * CELL[0], height=h * CELL[1]))
        browser.close()


main(sys.argv[1:])
