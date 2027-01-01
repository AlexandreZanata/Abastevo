"""Domino sprites: blank ivory tile (two orientations, same light), its painted back, and one drilled pip.
blender -b -t 3 --factory-startup -P tiles.py -- <out dir> v|h|back|pip|sv|sh   (sv and sh are the shadows alone: the page draws all shadows first, then all tiles)"""
import os, sys
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
a = sys.argv[sys.argv.index('--') + 1:]; out, what = a[0], a[1]
H = .30                                    # thickness of the tile
PX = 200                                   # pixels per half tile

def ivory(name='ivory', along='Y'):
    """Warm ivory with faint long fibres, so it does not look like plastic."""
    m = mat(name, '#F4E7C8', .27, 0, .55); nt = m.node_tree; b = nt.nodes['Principled BSDF']
    co = nt.nodes.new('ShaderNodeTexCoord'); mp = nt.nodes.new('ShaderNodeMapping')
    mp.inputs['Scale'].default_value = (13, .7, 1) if along == 'Y' else (.7, 13, 1)
    n = nt.nodes.new('ShaderNodeTexNoise'); n.inputs['Scale'].default_value = 3.2; n.inputs['Detail'].default_value = 5; n.inputs['Distortion'].default_value = .5
    r = nt.nodes.new('ShaderNodeValToRGB'); e = r.color_ramp.elements
    e[0].position = .30; e[0].color = srgb('#F0E1BD'); e[1].position = .66; e[1].color = srgb('#F5E9CC')
    nt.links.new(co.outputs['Object'], mp.inputs[0]); nt.links.new(mp.outputs[0], n.inputs[0]); nt.links.new(n.outputs[0], r.inputs[0]);
    # handled edges turn amber: the colour deepens where the surface leaves the flat face
    g = nt.nodes.new('ShaderNodeNewGeometry'); sp = nt.nodes.new('ShaderNodeSeparateXYZ'); mr = nt.nodes.new('ShaderNodeMapRange')
    mr.inputs[1].default_value = .93; mr.inputs[2].default_value = .22; mx = nt.nodes.new('ShaderNodeMix'); mx.data_type = 'RGBA'; mx.inputs[7].default_value = srgb('#A9793A')
    nt.links.new(g.outputs['Normal'], sp.inputs[0]); nt.links.new(sp.outputs[2], mr.inputs[0]); nt.links.new(mr.outputs[0], mx.inputs[0]); nt.links.new(r.outputs[0], mx.inputs[6]); nt.links.new(mx.outputs[2], b.inputs['Base Color'])
    b.inputs['Subsurface Weight'].default_value = .12; b.inputs['Subsurface Radius'].default_value = (.08, .05, .03)
    return m

def ball(r, loc, scale=(1, 1, 1), material=None):
    bpy.ops.mesh.primitive_uv_sphere_add(segments=64, ring_count=32, radius=r, location=loc); o = bpy.context.object; o.scale = scale
    if material: o.data.materials.append(material)
    for p in o.data.polygons: p.use_smooth = True
    return o

def cut(o, tool):
    b = o.modifiers.new('cut', 'BOOLEAN'); b.object = tool; b.operation = 'DIFFERENCE'; b.solver = 'EXACT'; b.material_mode = 'TRANSFER'
    tool.hide_render = True; tool.display_type = 'WIRE'

def finish(o):
    """Weighted normals must come after the cuts, or the flat face shades wrong."""
    w = o.modifiers.get('wn'); o.modifiers.remove(w); n = o.modifiers.new('wn', 'WEIGHTED_NORMAL'); n.keep_sharp = False; n.weight = 90

def face(w, h):
    """Blank tile of w x h halves with the dividing groove and the brass pin."""
    ax = 'Y' if h > w else 'X'
    t = rounded(w - .015, h - .015, H, r=.15, bevel=.088, material=ivory(along=ax), seg=8)
    L, T = (.80, .044) if ax == 'Y' else (.044, .80)
    edge = rounded(L + .03, T + .03, .2, r=.036, bevel=0, z=H - .008, material=t.data.materials[0])
    cut(t, edge); cut(t, rounded(L, T, .2, r=.0215, bevel=0, z=H - .045, material=mat('dark', '#241509', .5))); finish(t)
    pin = ball(.078, (0, 0, H - .004), (1, 1, .46), mat('brass', '#E3AC3C', .22, .7, .3))
    return [t, pin]

M = .84                                    # room for the shadow, both sides together
def canvas(w, h, shadow):
    sc = reset(size=max(w, h) + M, res=100, samples=24, shadow=shadow)
    sc.render.resolution_x = round((w + M) * PX); sc.render.resolution_y = round((h + M) * PX)

if what in ('v', 'h', 'sv', 'sh'):
    w, h = (1, 2) if what[-1] == 'v' else (2, 1); alone = what[0] == 's'
    canvas(w, h, alone)
    for o in face(w, h): o.visible_camera = not alone
    render(f'{out}/{"shadow" if alone else "tile"}_{what[-1]}.png')
elif what == 'back':
    canvas(1, 2, False)
    finish(rounded(.985, 1.985, H, r=.15, bevel=.088, material=ivory(), seg=8))
    # painted panel, a little sunk look comes from the dark line round it
    rounded(.80, 1.80, .02, r=.10, bevel=.008, z=H - .008, material=mat('line', '#5d0d05', .5))
    rounded(.765, 1.765, .045, r=.09, bevel=.02, z=H - .008, material=mat('red', '#C7301E', .22, 0, .9), seg=8)
    ball(.06, (0, 0, H + .034), (1, 1, .46), mat('brass', '#E3AC3C', .22, .7, .3))
    render(f'{out}/back.png')
elif what == 'pip':
    sc = reset(size=.30, res=96, samples=32)
    t = rounded(.985, .985, H, r=.15, bevel=.088, material=ivory(), seg=8)
    cut(t, ball(.30, (0, 0, H + .283), (1, 1, 1), t.data.materials[0]))           # worn edge of the hole
    cut(t, ball(.092, (0, 0, H + .012), (1, 1, .85), mat('paint', '#0B0907', .2, 0, .8))); finish(t)
    render(f'{out}/pip_raw.png')
