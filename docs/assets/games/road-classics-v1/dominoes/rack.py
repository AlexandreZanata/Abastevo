"""Wooden rack of the hand: tray.png (board with a sunk bed) and lip.png (front rail that holds the tiles).
blender -b -t 3 --factory-startup -P rack.py -- <out dir> tray|lip   unit: 1 = half a tile of the hand (54 px)"""
import os, sys
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
a = sys.argv[sys.argv.index('--') + 1:]; out, what = a[0], a[1]
W, HT, LIP, PX = 7.26, 3.24, .56, 142

def lights():
    """The studio lights moved far away, so a long piece is lit evenly."""
    for o in [o for o in bpy.data.objects if o.type == 'LIGHT']: bpy.data.objects.remove(o)
    for loc, sz, e, col in (((-8, 9.2, 13), 4.5, 1750, (1, .96, .9)), ((10, -4.6, 10), 8, 270, (.86, .93, 1))):
        l = bpy.data.lights.new('l', 'AREA'); l.size = sz; l.energy = e; l.color = col
        o = bpy.data.objects.new('l', l); bpy.context.scene.collection.objects.link(o); o.location = loc
        o.rotation_euler = (-Vector(loc)).to_track_quat('-Z', 'Y').to_euler()

def wood(name, dark=1., rough=.3, coat=.6, off=0.):
    m = mat(name, '#7a3f1d', rough, 0, coat); nt = m.node_tree; b = nt.nodes['Principled BSDF']
    co = nt.nodes.new('ShaderNodeTexCoord'); mp = nt.nodes.new('ShaderNodeMapping'); t = nt.nodes.new('ShaderNodeTexImage')
    t.image = bpy.data.images.load(f'{out}/work/rackwood.png'); mp.inputs['Scale'].default_value = (1 / 8, 1 / 4, 1); mp.inputs['Location'].default_value = (.5, .5 + off, 0)
    h = nt.nodes.new('ShaderNodeHueSaturation'); h.inputs['Value'].default_value = dark
    nt.links.new(co.outputs['Object'], mp.inputs[0]); nt.links.new(mp.outputs[0], t.inputs[0]); nt.links.new(t.outputs[0], h.inputs['Color']); nt.links.new(h.outputs[0], b.inputs['Base Color'])
    return m

def cut(o, tool):
    b = o.modifiers.new('cut', 'BOOLEAN'); b.object = tool; b.solver = 'EXACT'; b.material_mode = 'TRANSFER'; tool.hide_render = True

def finish(o):
    o.modifiers.remove(o.modifiers['wn']); n = o.modifiers.new('wn', 'WEIGHTED_NORMAL'); n.keep_sharp = False; n.weight = 90

brass = lambda: mat('brass', '#E3AC3C', .24, .7, .3)
def screw(x, y, z, r=.085):
    bpy.ops.mesh.primitive_uv_sphere_add(segments=48, ring_count=24, radius=r, location=(x, y, z)); s = bpy.context.object; s.scale = (1, 1, .4); s.data.materials.append(brass())
    for p in s.data.polygons: p.use_smooth = True
    c = rounded(r * 1.3, .026, .2, r=.012, bevel=0, z=z + r * .25, material=mat('slot', '#3a2208', .5)); c.location.x, c.location.y = x, y; c.rotation_euler.z = .5; cut(s, c)

h = HT if what == 'tray' else LIP
sc = reset(size=W + .5, res=100, samples=24, shadow=False); lights()
sc.render.resolution_x = round((W + .5) * PX); sc.render.resolution_y = round((h + .5) * PX)
if what == 'tray':
    t = rounded(W, HT, .42, r=.32, bevel=.09, material=wood('wood', 1., .42, .12), seg=8)
    cut(t, rounded(W - .30, HT - .34, 1, r=.2, bevel=0, z=.20, material=wood('bed', .17, .7, 0, .3))); finish(t)
else:
    t = rounded(W, LIP, .34, r=.2, bevel=.13, material=wood('wood', 1.1, .38, .2, .18), seg=10); finish(t)
    for x in (-1, 1): screw(x * (W / 2 - .30), 0, .335)
render(f'{out}/{what}.png')
