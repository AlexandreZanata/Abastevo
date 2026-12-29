"""One painted wooden crate per kind of piece, seen from above.
blender -b -t 3 --factory-startup -P crate.py -- <out dir> <I3,L3,...>
Body only: the page draws the shadow of the whole piece, so crates that touch do not shade each other.
Whole pieces for the games page: the same command with <blocks folder> and cover-1,cover-2 (then cover.py trims them)."""
import sys, os
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
args = sys.argv[sys.argv.index('--')+1:]; out, only = args[0], args[1].split(',')
# kind: paint, frame paint (a little deeper), symbol
C = {'T4': ('#FBB81C', '#F2A60E', 'sun'), 'O4': ('#3F9BD3', '#2C86BF', 'drop'), 'Z4': ('#148A52', '#0C7544', 'leaf'),
     'I4': ('#1C4E93', '#143F7C', 'diamond'), 'L4': ('#D0331F', '#B92614', 'star'), 'J4': ('#F5E6C2', '#EBD6A6', 'heart'),
     'S4': ('#8A1C3C', '#741230', 'flower'), 'I3': ('#F0701A', '#E25E0C', 'moon'), 'L3': ('#74C3AE', '#59AE98', 'wheel')}

def wood(name, color, sym=None, along='X', wear=.5, rough=.3, at=(0, 0)):
    """Enamel paint over wood: grain shows as relief and as a slight tone, edges are rubbed down to bare wood."""
    m = mat(name, color, rough, 0, .6); nt = m.node_tree; N = nt.nodes.new; L = nt.links.new; b = nt.nodes['Principled BSDF']
    def node(t, **k):
        n = N(t)
        for a, v in k.items(): setattr(n, a, v)
        return n
    def math_(op, a, bb):
        n = node('ShaderNodeMath', operation=op); n.use_clamp = True
        for i, v in enumerate((a, bb)):
            if isinstance(v, (int, float)): n.inputs[i].default_value = v
            else: L(v, n.inputs[i])
        return n.outputs[0]
    geo = node('ShaderNodeNewGeometry'); info = node('ShaderNodeObjectInfo')
    off = node('ShaderNodeVectorMath', operation='SCALE'); L(info.outputs['Random'], off.inputs[3]); off.inputs[0].default_value = (37, 17, 5)
    add = node('ShaderNodeVectorMath', operation='ADD'); L(geo.outputs['Position'], add.inputs[0]); L(off.outputs[0], add.inputs[1])
    mp = node('ShaderNodeMapping'); mp.inputs['Scale'].default_value = (2.2, 26, 1) if along == 'X' else (26, 2.2, 1); L(add.outputs[0], mp.inputs[0])
    gr = node('ShaderNodeTexNoise'); gr.inputs['Detail'].default_value = 4; gr.inputs['Scale'].default_value = 1; gr.inputs['Distortion'].default_value = .5; L(mp.outputs[0], gr.inputs['Vector'])
    patch = node('ShaderNodeTexNoise'); patch.inputs['Scale'].default_value = 7; patch.inputs['Detail'].default_value = 5; L(add.outputs[0], patch.inputs['Vector'])
    # paint, optionally with the symbol, times the grain tone
    col = node('ShaderNodeRGB'); col.outputs[0].default_value = srgb(color); paint = col.outputs[0]
    if sym:
        im = node('ShaderNodeTexImage'); im.image = bpy.data.images.load(f'{SPRITES}/sym_{sym}.png'); im.extension = 'CLIP'
        sm = node('ShaderNodeMapping'); s = 1/.665; sm.inputs['Scale'].default_value = (s, s, 1); sm.inputs['Location'].default_value = (.5-s*at[0], .5-s*at[1], 0)
        L(geo.outputs['Position'], sm.inputs[0]); L(sm.outputs[0], im.inputs[0])
        mx = node('ShaderNodeMix', data_type='RGBA'); L(im.outputs['Alpha'], mx.inputs[0]); L(paint, mx.inputs[6]); L(im.outputs['Color'], mx.inputs[7]); paint = mx.outputs[2]
    tone = node('ShaderNodeMapRange'); tone.inputs[1].default_value = .3; tone.inputs[2].default_value = .7; tone.inputs[3].default_value = .84; tone.inputs[4].default_value = 1.06; L(gr.outputs['Fac'], tone.inputs[0])
    hsv = node('ShaderNodeHueSaturation'); L(paint, hsv.inputs['Color']); L(tone.outputs[0], hsv.inputs['Value'])
    # rubbed edges
    bv = node('ShaderNodeBevel'); bv.samples = 6; bv.inputs['Radius'].default_value = .02
    dot = node('ShaderNodeVectorMath', operation='DOT_PRODUCT'); L(bv.outputs[0], dot.inputs[0]); L(geo.outputs['Normal'], dot.inputs[1])
    edge = math_('SUBTRACT', 1.0, dot.outputs['Value'])
    rub = math_('MULTIPLY', math_('MULTIPLY', edge, 14.0), math_('MULTIPLY', math_('SUBTRACT', patch.outputs['Fac'], 0.58-wear*.2), 6.0))
    w = node('ShaderNodeMix', data_type='RGBA'); L(rub, w.inputs[0]); L(hsv.outputs[0], w.inputs[6]); w.inputs[7].default_value = srgb('#D8AE74'); L(w.outputs[2], b.inputs['Base Color'])
    bp = node('ShaderNodeBump'); bp.inputs['Strength'].default_value = .35; bp.inputs['Distance'].default_value = .012; L(gr.outputs['Fac'], bp.inputs['Height']); L(bp.outputs[0], b.inputs['Normal'])
    return m

def slab(cx, cy, w, h, d, z, m, r=.02, bevel=.014):
    o = rounded(w, h, d, r=r, bevel=bevel, z=z, material=m, seg=4); o.location.x, o.location.y = cx, cy; return o

def crate(k, x=0, y=0):
    """One crate of kind k with its middle at x, y."""
    paint, frame, sym = C[k]
    slab(x, y, .95, .95, .05, 0, mat('dark', '#1d120a', .9), r=.05)
    # three planks a little below the frame
    pm = wood('plank', paint, sym, 'X', .3, at=(x, y))
    for i in (-1, 0, 1): slab(x, y+i*.232, .76, .222, .12, .02, pm, r=.012, bevel=.012)
    # frame: top and bottom boards run through, side boards sit between them
    fx, fy = wood('fx', frame, None, 'X', .75), wood('fy', frame, None, 'Y', .75)
    B = .148; e = .482 - B/2
    for s in (-1, 1): slab(x, y+s*e, .964, B, .22, .02, fx, r=.03, bevel=.022)
    for s in (-1, 1): slab(x+s*e, y, B, .964-2*B-.008, .205, .02, fy, r=.012, bevel=.022)
    # nails with a round head
    steel = mat('nail', '#C9C2B4', .3, .85)
    for sx in (-1, 1):
        for sy in (-1, 1):
            bpy.ops.mesh.primitive_uv_sphere_add(radius=.03, segments=20, ring_count=12, location=(x+sx*e, y+sy*e, .238)); n = bpy.context.object; n.scale.z = .6
            n.data.materials.append(steel); bpy.ops.object.shade_smooth()

def cover(k, cells):
    """A whole piece as cover art, no ground shadow. Parallel light, so that the far crates are as bright as the near ones."""
    W, H = max(c for r, c in cells)+1, max(r for r, c in cells)+1
    sc = reset(size=max(W, H), res=264, samples=32, shadow=False); sc.render.resolution_x, sc.render.resolution_y = W*264, H*264
    for o in [o for o in sc.collection.objects if o.type == 'LIGHT']: bpy.data.objects.remove(o)
    for loc, en, ang, col in (((-2.6, 3.0, 4.2), 2.9, 14, (1, .96, .9)), ((3.2, -1.5, 3.2), .45, 40, (.86, .93, 1))):
        l = bpy.data.lights.new('s', 'SUN'); l.energy = en; l.angle = math.radians(ang); l.color = col
        o = bpy.data.objects.new('s', l); sc.collection.objects.link(o); o.rotation_euler = (-Vector(loc)).to_track_quat('-Z', 'Y').to_euler()
    dark = mat('join', '#1d120a', .9)
    for r, c in cells:
        x, y = c-(W-1)/2, (H-1)/2-r; crate(k, x, y)
        # dark strip under the joint of two crates, so that the ground does not show through the piece
        if (r, c+1) in cells: slab(x+.5, y, .2, .9, .05, -.03, dark, r=.01, bevel=.004)
        if (r+1, c) in cells: slab(x, y-.5, .9, .2, .05, -.03, dark, r=.01, bevel=.004)

SPRITES = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'sprites')
# cells of the first orientation in rules.js, [row, col]; cover-2-alt is not a piece of the game (red stars have four crates)
COVERS = {'cover-1': ('T4', [(0, 1), (1, 0), (1, 1), (1, 2)]), 'cover-2': ('L3', [(0, 0), (1, 0), (1, 1)]), 'cover-2-alt': ('L4', [(0, 0), (1, 0), (1, 1)])}
for k in only:
    if k in COVERS: cover(*COVERS[k]); render(f'{out}/{k}.png')
    else: reset(size=1.0, res=264, samples=32, shadow=False); crate(k); render(f'{out}/crate_{k}.png')
