"""Trims the cover pieces that crate.py rendered and puts them in this folder. Usage: cover.py <folder with the renders>
Prints the size, so the games page can keep the scale: one crate is 264 px wide in every file."""
import sys, pathlib
from PIL import Image
D = pathlib.Path(__file__).resolve().parent
for n in ('cover-1', 'cover-2', 'cover-2-alt'):
    f = pathlib.Path(sys.argv[1])/f'{n}.png'
    if not f.exists(): continue
    im = Image.open(f).convert('RGBA'); box = im.getchannel('A').point(lambda a: 255 if a > 3 else 0).getbbox(); im = im.crop(box); im.save(D/f'{n}.png', optimize=True)
    a = im.getchannel('A'); w, h = im.size
    print(n, im.size, 'cut from', box, 'clear pixels', round(100*a.histogram()[0]/(w*h), 1), '%')
