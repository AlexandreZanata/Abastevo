import sys, os
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
out=sys.argv[sys.argv.index('--')+1]
NS=len(sys.argv)>sys.argv.index('--')+3  # third argument: no shadow, for covers
C={'2':'#F8ECD0','4':'#F3D9A0','8':'#F2B12B','16':'#EB8A1E','32':'#DE5B22','64':'#C52B1C','128':'#8E1B2C','256':'#1F6FA8','512':'#17456F','1024':'#0E6B45','2048':'#151311'}
rim={'2048':'#E2B24A'}
only=sys.argv[sys.argv.index('--')+2].split(',')
for k,c in C.items():
    if k not in only: continue
    reset(size=1.16, res=288, samples=24, shadow=not NS)
    # enamel plate: dark steel edge, thin contrasting line, domed glossy face
    rounded(1.0,1.0,.07,r=.15,bevel=.03,material=mat('edge',rim.get(k,'#2A2622'),.4,.7 if k=='2048' else .2))
    face=rounded(.94,.94,.13,r=.13,bevel=.055,z=.02,material=mat('face',c,.22,0,.9),seg=10)
    render(f'{out}/{"c" if NS else "t"}{k}.png')
