# Empty foundation slots: a sunk enamel plate with the suit in brass relief. Same outlines as deck.js.
import os, sys, re, math
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
import bmesh
out, only = sys.argv[sys.argv.index('--')+1], sys.argv[sys.argv.index('--')+2].split(',')
js=open(out+'/deck.js').read(); SUIT={k:re.search(r"\n    %s: '([^']+)'"%k,js).group(1) for k in 'hdsc'}
def outline(d):
    tok=re.findall(r'[MCLAZ]|-?\d*\.?\d+',d); pts=[]; i=0; cmd=''
    def n():
        nonlocal i; i+=1; return float(tok[i-1])
    while i<len(tok):
        if tok[i].isalpha(): cmd=tok[i]; i+=1
        if cmd=='Z': continue
        if cmd in 'ML': pts.append((n(),n()))
        elif cmd=='C':
            p=pts[-1]; a,b,c=(n(),n()),(n(),n()),(n(),n())
            for k in range(1,15):
                t=k/14; u=1-t; pts.append(tuple(u**3*p[q]+3*u*u*t*a[q]+3*u*t*t*b[q]+t**3*c[q] for q in (0,1)))
        elif cmd=='A':
            r=n(); n(); n(); big=n(); sw=n(); q=(n(),n()); p=pts[-1]; dx,dy=(q[0]-p[0])/2,(q[1]-p[1])/2; h=math.hypot(dx,dy); r=max(r,h)
            k=math.sqrt(max(0,r*r-h*h))/h*(1 if big!=sw else -1); cx,cy=(p[0]+q[0])/2-k*dy*1,(p[1]+q[1])/2+k*dx
            a0=math.atan2(p[1]-cy,p[0]-cx); a1=math.atan2(q[1]-cy,q[0]-cx)
            if sw and a1<a0: a1+=2*math.pi
            if not sw and a1>a0: a1-=2*math.pi
            for k in range(1,25): a=a0+(a1-a0)*k/24; pts.append((cx+r*math.cos(a),cy+r*math.sin(a)))
    if math.dist(pts[0],pts[-1])<.5: pts.pop()
    return pts
def relief(d,s,h,w,z,m,n=150):
    # puffed suit: height grows as a quarter circle over the first w units from the outline
    import numpy as np
    P=np.array(outline(d))*[s,-s]; Q=np.roll(P,-1,0); half=.056*8.6*s/.0070*.9; g=np.linspace(-half,half,n); X,Y=np.meshgrid(g,g); xy=np.stack([X.ravel(),Y.ravel()],1)
    v=Q-P; L=(v**2).sum(1); dist=np.full(len(xy),9.); inside=np.zeros(len(xy),bool)
    for i in range(len(P)):
        if L[i]<1e-12: continue
        u=np.clip(((xy-P[i])@v[i])/L[i],0,1); dist=np.minimum(dist,np.hypot(*(xy-P[i]-u[:,None]*v[i]).T))
        c=(P[i,1]>xy[:,1])!=(Q[i,1]>xy[:,1])
        if P[i,1]!=Q[i,1]: inside^=c&(xy[:,0]<v[i,0]*(xy[:,1]-P[i,1])/(P[i,1]-Q[i,1])*-1+P[i,0])
    sd=np.where(inside,dist,-dist); k=np.clip(sd/w,0,1); H=np.where(sd>0,.02+h*np.sqrt(1-(1-k)**2),np.maximum(-.05,sd*3))+z
    me=bpy.data.meshes.new('s'); idx=np.arange(n*n).reshape(n,n); near=sd.reshape(n,n)>-.03
    F=[(int(idx[j,i]),int(idx[j,i+1]),int(idx[j+1,i+1]),int(idx[j+1,i])) for j in range(n-1) for i in range(n-1) if near[j,i] and near[j+1,i+1] and near[j,i+1] and near[j+1,i]]
    me.from_pydata([(float(x),float(y),float(q)) for (x,y),q in zip(xy,H)],[],F); me.materials.append(m)
    for p in me.polygons: p.use_smooth=True
    ob=bpy.data.objects.new('s',me); bpy.context.scene.collection.objects.link(ob)
def flat(m): m.node_tree.nodes['Principled BSDF'].inputs['Specular IOR Level'].default_value=0; return m
def tray():
    # rail of the table: a glossy amber tube on a dark lip, cut in nine parts by CSS border-image (62 px corners of 288)
    reset(size=2.2,res=288,samples=48)
    for rad,z,m in ((.062,.0,flat(mat('lip','#021A11',1.0))),(.040,.055,mat('tube','#F6AE1C',.18,.1,1.0))):
        cu=bpy.data.curves.new('c','CURVE'); cu.dimensions='3D'; cu.bevel_depth=rad; cu.bevel_resolution=8; sp=cu.splines.new('POLY'); P=[]; r=.40; e=1.0
        for cx,cy,a0 in ((e-r,e-r,0),(-e+r,e-r,90),(-e+r,-e+r,180),(e-r,-e+r,270)):
            for i in range(33): a=math.radians(a0+90*i/32); P.append((cx+r*math.cos(a),cy+r*math.sin(a)))
        sp.points.add(len(P)-1); sp.use_cyclic_u=True; sp.use_smooth=True
        for q,(x,y) in zip(sp.points,P): q.co=(x,y,z,1)
        ob=bpy.data.objects.new('c',cu); cu.materials.append(m); bpy.context.scene.collection.objects.link(ob)
    render(f'{out}/rail.png')
if 'tray' in only: tray(); only.remove('tray')
for k in only:
    reset(size=1.75,res=288,samples=24)
    R=378/240
    rounded(1.0,R,.05,r=.095,bevel=.02,material=mat('rim','#F0B02E',.25,.25,.8))
    rounded(.945,R-.055,.056,r=.07,bevel=.012,z=.002,material=mat('dark','#06261A',.5))
    rounded(.90,R-.10,.062,r=.055,bevel=.02,z=.004,material=flat(mat('plate','#00482C',.6)))
    relief(SUIT[k],.0070,.13,.17,.055,mat('brass','#FFBE30',.2,.05,.8))
    render(f'{out}/slot-{k}.png')
