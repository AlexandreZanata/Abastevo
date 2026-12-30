# cloth.png: fine weave, neutral light and dark points with low alpha. Seeded, so it always gives the same tile.
from PIL import Image
import random
random.seed(5); n=256; im=Image.new('RGBA',(n,n)); p=im.load()
for y in range(n):
    for x in range(n):
        w=(1 if (x//2+y//2)%2 else -1)*7+random.gauss(0,13)
        p[x,y]=(255,255,220,int(min(40,w))) if w>0 else (0,0,0,int(min(60,-w*1.5)))
im.save('cloth.png')
