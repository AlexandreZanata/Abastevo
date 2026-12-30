# Crops the render of cover.py to its own pixels and brings it to 340 px wide.
from PIL import Image
s = Image.open('tmp/cover-raw.png').convert('RGBA'); s = s.crop(s.getchannel('A').point(lambda v: 255 if v > 8 else 0).getbbox())
# premultiplied, so that no dark or light line appears on the edge
s = s.convert('RGBa').resize((340, round(340 * s.height / s.width)), Image.LANCZOS).convert('RGBA'); s.save('cover-1.png'); print(s.size)
