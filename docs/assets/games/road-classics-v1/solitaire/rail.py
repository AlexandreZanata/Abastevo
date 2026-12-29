# Joins the nine parts of rail.png (corners of 84 px) into the frame of the table: 412 x 420 dp at 2.625.
from PIL import Image
W,H,C=1082,round(420*2.625),84; s=Image.open('rail.png'); n=s.width; o=Image.new('RGBA',(W,H))
xs=[(0,C,0,C),(C,n-C,C,W-C),(n-C,n,W-C,W)]; ys=[(0,C,0,C),(C,n-C,C,H-C),(n-C,n,H-C,H)]
for a,b,x0,x1 in xs:
    for c,d,y0,y1 in ys:
        if (a,c)!=(C,C): o.paste(s.crop((a,c,b,d)).resize((x1-x0,y1-y0),Image.BICUBIC),(x0,y0))
o.save('rail-full.png')
