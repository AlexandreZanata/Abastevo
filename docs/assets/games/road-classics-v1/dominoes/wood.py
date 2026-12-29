"""Near-black painted boards with the warm grain showing through. wood.py out.png [w h] [planks] [h|v] [preto|rack] [seed]
Table: wood.py wood.png 1082 1664 4 v preto 11"""
import sys, numpy as np
from PIL import Image
out = sys.argv[1]; W, HH = (int(sys.argv[2]), int(sys.argv[3])) if len(sys.argv) > 3 else (1082, 1664)
N = int(sys.argv[4]) if len(sys.argv) > 4 else 5; ax = sys.argv[5] if len(sys.argv) > 5 else 'h'
PAL = sys.argv[6] if len(sys.argv) > 6 else 'preto'; rg = np.random.default_rng(int(sys.argv[7]) if len(sys.argv) > 7 else 7)
COL = {'preto': ((14, 11, 9), (45, 28, 17), (76, 48, 28)), 'rack': ((62, 26, 11), (132, 63, 27), (190, 108, 52))}[PAL]
# bends of the grain (long, longest, knots) and worn patches (large, small): the table stays calm behind the tiles, the rack is lively
B1, B2, KNOT, W1, W2 = (.25, .35, 1.4, .09, .07) if PAL == 'preto' else (.55, 1.0, 3.2, .30, .16)
# u runs across the grain, v along it
U, V = (HH, W) if ax == 'h' else (W, HH)

def noise(nu, nv):
    """Smooth value noise with nu x nv cells over the picture, about -1..1."""
    g = rg.normal(size=(max(2, int(nu)) + 3, max(2, int(nv)) + 3)).astype('f4')
    return np.asarray(Image.fromarray(g).resize((V, U), Image.BICUBIC)) * .9

u = np.linspace(0, 1, U, dtype='f4')[:, None] * np.ones((1, V), 'f4'); v = np.linspace(0, V / U, V, dtype='f4')[None, :] * np.ones((U, 1), 'f4')
h = np.zeros((U, V), 'f4'); tone = np.zeros((U, V), 'f4'); seam = np.ones((U, V), 'f4'); lip = np.zeros((U, V), 'f4')
edges = np.linspace(0, 1, N + 1)
F = 568 / U if PAL == 'rack' else 1                    # same pattern at any size of the rack texture
fib = noise(U * F / 2.2, V * F / 150) * .6 + noise(U * F / 5, V * F / 260) * .5; pores = noise(U * F / 1.6, V * F / 46)
for i in range(N):
    a, b = edges[i], edges[i + 1]; m = (u >= a) & (u <= b)
    f = (u - a) * N * (5.2 + rg.random() * 3) * (2.6 if PAL == 'rack' else 1) + noise(3 * N, 3) * B1 + noise(1.2 * N, 2) * B2 + noise(9 * N, 7) * .16 + rg.random() * 5
    for _ in range(rg.integers(1, 3)):                       # the rings bend round a knot
        ku, kv = a + (b - a) * rg.uniform(.15, .85), rg.uniform(.05, V / U - .05); s = rg.uniform(.10, .2) / N * 2
        f = f + rg.choice([-1, 1]) * KNOT * np.exp(-(((u - ku) / s) ** 2 + ((v - kv) / (s * 3.6)) ** 2))
    t = f - np.floor(f); ring = np.clip(t / .72, 0, 1) ** 1.7 * np.clip((1 - t) / .10, 0, 1)   # slow rise, sharp fall
    h = np.where(m, ring, h); tone = np.where(m, rg.uniform(-.10, .10), tone)
    d = np.minimum(u - a, b - u) * U
    if PAL == 'preto': d = np.minimum(u - a if i else 1, b - u if i < N - 1 else 1) * U     # no joint at the edge of the screen
    seam = np.where(m, np.clip((d - .8) / 3.2, 0, 1), seam); lip = np.where(m & (u - a < .5 * (b - a)), np.exp(-((d - 5) / 2.2) ** 2), lip)
wear = np.clip(.62 + noise(6, 4) * W1 + noise(16, 9) * W2, .15, 1.15)
warm = np.clip(h * .78 + .16 + fib * .17, 0, 1) * wear * (1 + tone)
warm = warm * (1 - .42 * np.clip((pores - .85) / .7, 0, 1))
height = h * .9 + fib * .35
gu = np.gradient(height, axis=0); light = np.clip(gu * 2.2, -.30, .42)
c0, c1, c2 = (np.array(c, 'f4') for c in COL)
w = warm[..., None]; rgb = np.where(w < .6, c0 + (c1 - c0) * (w / .6), c1 + (c2 - c1) * ((w - .6) / .4))
rgb = rgb * (1 + light[..., None]) + lip[..., None] * np.array((34, 24, 16), 'f4')
rgb = rgb * (.12 + .88 * seam[..., None])
if ax == 'v': rgb = rgb.transpose(1, 0, 2)
if PAL == 'preto':
    yy, xx = np.mgrid[0:HH, 0:W].astype('f4')
    r = np.hypot((xx / W - .48) / .85, (yy / HH - .38) / .8)
    rgb = rgb * np.clip(1.35 - 1.0 * r ** 1.5, .42, 1.35)[..., None]
Image.fromarray(np.clip(rgb, 0, 255).astype('u1')).save(out); print('ok', out)
