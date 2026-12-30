"""Cuts the drilled pip out of its ivory sample: the edge fades, so it sits on any part of the tile."""
import numpy as np
from PIL import Image
im = np.asarray(Image.open('pip_raw.png').convert('RGBA')).astype('f4'); n = im.shape[0]
y, x = np.mgrid[0:n, 0:n] + .5 - n / 2; r = np.hypot(x, y)
im[..., 3] *= np.clip((40 - r) / 8, 0, 1)
Image.fromarray(im.astype('u1')).save('pip.png')
