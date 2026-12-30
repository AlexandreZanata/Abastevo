# Cover of the games page: a fan of three real cards of the deck, seen from above. No ground, no ground shadow; the cards only shade each other.
# 1) kit/shot.py cover.html tmp/faces.png 720 378 2   2) blender -b -t 3 --factory-startup -P cover.py -- <folder>   3) cover_crop.py
import os, sys, math
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
out=sys.argv[sys.argv.index('--')+1]
R, A, D = 378/240, 20, 2.05                     # height of a card, angle between cards, distance of the turning point
reset(size=2.95, res=760, samples=40, shadow=False)
for l in bpy.data.lights: l.energy *= .88          # cream stays cream under the key light
img=bpy.data.images.load(out+'/tmp/faces.png')
def face(i):
    m=mat('face%d'%i,'#FFFFFF',.5,0,.12); nt=m.node_tree; b=nt.nodes['Principled BSDF']; b.inputs['Specular IOR Level'].default_value=.2; N=nt.nodes.new
    tc=N('ShaderNodeTexCoord'); mp=N('ShaderNodeMapping'); tx=N('ShaderNodeTexImage'); tx.image=img; tx.extension='EXTEND'; tx.interpolation='Cubic'
    mp.inputs['Scale'].default_value=(.996/3,.996/R,1); mp.inputs['Location'].default_value=((i+.5)/3,.5,0)
    nt.links.new(tc.outputs['Object'],mp.inputs[0]); nt.links.new(mp.outputs[0],tx.inputs[0]); nt.links.new(tx.outputs[0],b.inputs['Base Color'])
    return m
top=D*math.cos(math.radians(A))+R/2*math.cos(math.radians(A))+.5*math.sin(math.radians(A)); low=D*math.cos(math.radians(A))-R/2*math.cos(math.radians(A))-.5*math.sin(math.radians(A)); mid=(top+low)/2
for i in range(3):
    a=math.radians(A*(1-i)); o=rounded(1.0,R,.05,r=.095,bevel=.016,z=.02+i*.075,material=face(i))
    o.rotation_euler=(0,0,a); o.location.x=-D*math.sin(a); o.location.y=D*math.cos(a)-mid
render(out+'/tmp/cover-raw.png')
