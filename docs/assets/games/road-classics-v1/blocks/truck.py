"""Parts of the truck body, each one its own sprite with a clear ground (shadows on the ground are drawn by the page).
blender -b -t 3 --factory-startup -P truck.py -- <out dir> <floor,side_l,side_r,tail,head,cab,tyre,tank>
Unit: 1 = one cell. 96 pixels per cell."""
import sys, os, random
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
sys.argv_keep = sys.argv[:]
from studio import *
args = sys.argv[sys.argv.index('--')+1:]; out, only = args[0], args[1].split(',')
PX = 96

def scene(w, h, samples=32):
    """Like reset(), for long parts: parallel light from the same directions, so one end is not darker than the other."""
    sc = reset(size=max(w, h), res=64, samples=samples, shadow=False)
    sc.render.resolution_x, sc.render.resolution_y = round(w*PX), round(h*PX)
    for o in [o for o in sc.collection.objects if o.type == 'LIGHT']: bpy.data.objects.remove(o)
    for loc, e, ang, col in (((-2.6, 3.0, 4.2), 2.9, 14, (1, .96, .9)), ((3.2, -1.5, 3.2), .45, 40, (.86, .93, 1))):
        l = bpy.data.lights.new('s', 'SUN'); l.energy = e; l.angle = math.radians(ang); l.color = col
        o = bpy.data.objects.new('s', l); sc.collection.objects.link(o); o.rotation_euler = (-Vector(loc)).to_track_quat('-Z', 'Y').to_euler()

def wood(name, color, along='X', wear=.5, rough=.35, bare='#D8AE74', coat=.5, tone=(.82, 1.06), grain=1.0, dirt=0.0):
    m = mat(name, color, rough, 0, coat); nt = m.node_tree; L = nt.links.new; b = nt.nodes['Principled BSDF']
    N = nt.nodes.new
    geo, info = N('ShaderNodeNewGeometry'), N('ShaderNodeObjectInfo')
    off = N('ShaderNodeVectorMath'); off.operation = 'SCALE'; off.inputs[0].default_value = (37, 17, 5); L(info.outputs['Random'], off.inputs[3])
    add = N('ShaderNodeVectorMath'); L(geo.outputs['Position'], add.inputs[0]); L(off.outputs[0], add.inputs[1])
    mp = N('ShaderNodeMapping'); mp.inputs['Scale'].default_value = (1.1, 22, 1) if along == 'X' else (22, 1.1, 1); L(add.outputs[0], mp.inputs[0])
    gr = N('ShaderNodeTexNoise'); gr.inputs['Scale'].default_value = grain; gr.inputs['Detail'].default_value = 5; gr.inputs['Distortion'].default_value = .7; L(mp.outputs[0], gr.inputs['Vector'])
    pt = N('ShaderNodeTexNoise'); pt.inputs['Scale'].default_value = 3.5; pt.inputs['Detail'].default_value = 6; L(add.outputs[0], pt.inputs['Vector'])
    tn = N('ShaderNodeMapRange'); tn.inputs[1].default_value = .3; tn.inputs[2].default_value = .7; tn.inputs[3].default_value, tn.inputs[4].default_value = tone; L(gr.outputs['Fac'], tn.inputs[0])
    hs = N('ShaderNodeHueSaturation'); hs.inputs['Color'].default_value = srgb(color); L(tn.outputs[0], hs.inputs['Value'])
    bv = N('ShaderNodeBevel'); bv.samples = 6; bv.inputs['Radius'].default_value = .025
    dt = N('ShaderNodeVectorMath'); dt.operation = 'DOT_PRODUCT'; L(bv.outputs[0], dt.inputs[0]); L(geo.outputs['Normal'], dt.inputs[1])
    def mth(op, a, c):
        n = N('ShaderNodeMath'); n.operation = op; n.use_clamp = True
        for i, v in enumerate((a, c)):
            if isinstance(v, (int, float)): n.inputs[i].default_value = v
            else: L(v, n.inputs[i])
        return n.outputs[0]
    rub = mth('MULTIPLY', mth('MULTIPLY', mth('SUBTRACT', 1., dt.outputs['Value']), 14.), mth('MULTIPLY', mth('SUBTRACT', pt.outputs['Fac'], .58-wear*.2), 6.))
    mx = N('ShaderNodeMix'); mx.data_type = 'RGBA'; L(rub, mx.inputs[0]); L(hs.outputs[0], mx.inputs[6]); mx.inputs[7].default_value = srgb(bare)
    c = mx.outputs[2]
    if dirt:
        d = N('ShaderNodeMix'); d.data_type = 'RGBA'; L(mth('MULTIPLY', mth('SUBTRACT', pt.outputs['Fac'], .42), dirt*4), d.inputs[0]); L(c, d.inputs[6]); d.inputs[7].default_value = srgb('#1c120b'); c = d.outputs[2]
    L(c, b.inputs['Base Color'])
    bp = N('ShaderNodeBump'); bp.inputs['Strength'].default_value = .4; bp.inputs['Distance'].default_value = .012; L(gr.outputs['Fac'], bp.inputs['Height']); L(bp.outputs[0], b.inputs['Normal'])
    return m

def slab(cx, cy, w, h, d, z, m, r=.02, bevel=.015):
    o = rounded(w, h, d, r=r, bevel=bevel, z=z, material=m, seg=4); o.location.x, o.location.y = cx, cy; return o
def dome(x, y, z, r, m, flat=.55):
    bpy.ops.mesh.primitive_uv_sphere_add(radius=r, segments=32, ring_count=16, location=(x, y, z)); o = bpy.context.object; o.scale.z = flat; o.data.materials.append(m); bpy.ops.object.shade_smooth(); return o
def rod(a, b, r, m, r2=None):
    a, b = Vector(a), Vector(b); d = b-a
    bpy.ops.mesh.primitive_cone_add(radius1=r, radius2=r if r2 is None else r2, depth=d.length, vertices=40, location=(a+b)/2); o = bpy.context.object
    o.rotation_euler = d.to_track_quat('Z', 'Y').to_euler(); o.data.materials.append(m); bpy.ops.object.shade_smooth(); return o

BLUE, AMBER, CREAM, RED = '#0E4585', '#EFA91C', '#F3E4BE', '#C22C1A'
def steel(): return mat('steel', '#25282c', .38, .3, .5)
def brass(): return mat('brass', '#E8B03C', .25, .45, .6)
def chrome(): return mat('chrome', '#EDEFF0', .16, .8, .6)

def floor():
    # Oiled reddish brown: a clear colour of its own, but every crate must stay lighter or more vivid than it.
    tones = '#5A2C0F', '#4C250B', '#66330F'
    scene(3, 14, 24)
    for i in range(3):
        m = wood(f'f{i}', tones[i], 'Y', .55, .5, '#9a683c', 0, (.7, 1.16), dirt=.12)
        m.node_tree.nodes['Principled BSDF'].inputs['Specular IOR Level'].default_value = .12   # white shine turned the brown into plum gray
        slab(i-1, 0, .972, 14.4, .1, -.1, m, r=.01, bevel=.02)
        for y in (-5.25, -1.75, 1.75, 5.25):
            for dx in (-.24, .24): dome(i-1+dx, y, -.002, .042, mat('bolt', '#4a4038', .45, .6), .35)

def side(s):
    """One segment of a side board, 3.5 cells long. s = -1 left, 1 right. x = 0 is the middle of the board, .78 wide."""
    scene(.78, 3.5)
    slab(0, 0, .74, 4, .3, 0, mat('d', '#0c1a28', .7), r=.01)
    slab(-s*.325, 0, .13, 4, .36, 0, wood('in', '#B9773A', 'Y', .4, .3, '#e2b27a', .7), r=.01, bevel=.03)     # varnished lip next to the load
    slab(s*.035, 0, .565, 4, .3, .02, wood('p', BLUE, 'Y', .5), r=.01, bevel=.02)
    slab(s*.35, 0, .08, 4, .36, 0, wood('o', AMBER, 'Y', .5), r=.01, bevel=.025)

def strap():
    """Iron strap across a side board, with two brass bolts."""
    scene(.84, .3); slab(0, 0, .8, .22, .4, 0, steel(), r=.03, bevel=.03)
    for dx in (-.26, .26): dome(dx, 0, .4, .06, brass())

def tail():
    """Tail board let down behind the truck: painted boards, amber battens, lamps at both ends, hinges below."""
    W, H = 10.56, 1.84; scene(W, H)
    y0 = .1
    slab(0, y0, W-.06, 1.6, .1, 0, mat('d', '#0c1a28', .7), r=.08)
    for i in (-1, 0, 1): slab(0, y0+i*.42, W-.2, .41, .16, .02, wood(f't{i}', BLUE, 'X', .5), r=.02, bevel=.02)
    for i in (-1, 1): slab(0, y0+i*.745, W-.04, .11, .24, .02, wood(f'b{i}', AMBER, 'X', .5), r=.03, bevel=.025)
    st, ch = steel(), chrome()
    for s in (-1, 1):   # one tall lamp with three lenses in a bright rim
        x = s*(W/2-.4); slab(x, y0, .62, 1.3, .24, .03, ch, r=.16, bevel=.05)
        slab(x, y0, .5, 1.18, .02, .26, mat('gap', '#2a0d08', .5), r=.12, bevel=.005)
        for dy, h, c in ((.36, .42, '#E98A06'), (-.09, .42, '#C9130C'), (-.44, .22, '#F4F1E6')):
            g = mat('lens', c, .1, 0, 1.); b = g.node_tree.nodes['Principled BSDF']; b.inputs['Emission Color'].default_value = srgb(c); b.inputs['Emission Strength'].default_value = .18
            slab(x, y0+dy, .46, h, .12, .24, g, r=.09, bevel=.07)
    for x in (-3.6, -1.2, 1.2, 3.6):
        slab(x, -.76, .5, .3, .3, 0, st, r=.04, bevel=.03); rod((x-.3, -.8, .3), (x+.3, -.8, .3), .07, st); [dome(x+d, -.7, .3, .045, brass()) for d in (-.13, .13)]

def head():
    """Headboard between the load and the cab."""
    W, H = 10.56, .66; scene(W, H)
    slab(0, 0, W-.06, .6, .3, 0, mat('d', '#0c1a28', .7), r=.05)
    slab(0, .22, W-.04, .13, .4, 0, wood('in', '#B9773A', 'X', .4, .3, '#e2b27a', .7), r=.02, bevel=.03)
    slab(0, -.02, W-.06, .33, .34, .02, wood('p', BLUE, 'X', .5), r=.02, bevel=.02)
    slab(0, -.25, W-.04, .1, .4, 0, wood('o', AMBER, 'X', .5), r=.03, bevel=.025)
    for x in (-4.9, 4.9):
        slab(x, 0, .22, .64, .44, 0, steel(), r=.02, bevel=.025)
        for dy in (-.17, .17): dome(x, dy, .44, .055, brass())

def cab():
    """Cab roof seen from above, whole, with clearance lamps and mirrors."""
    W, H = 11.4, 1.5; scene(W, H)
    paint = mat('cab', RED, .2, 0, 1.); ch = chrome(); dark = mat('dk', '#15171a', .5)
    slab(0, 0, 9.5, 1.24, .6, 0, paint, r=.42, bevel=.2)
    slab(0, 0, 8.9, .98, .14, .56, paint, r=.32, bevel=.07)       # raised roof panel
    for s in (-1, 1):
        rod((s*4.6, -.12, .35), (s*5.1, -.05, .35), .05, dark); slab(s*5.3, -.06, .42, .86, .3, .2, dark, r=.14, bevel=.08)
        slab(s*5.3, -.06, .3, .7, .06, .48, mat('cap', RED, .2, 0, 1.), r=.1, bevel=.03)
        am = mat('am', '#F59A00', .15, 0, 1.); b = am.node_tree.nodes['Principled BSDF']; b.inputs['Emission Color'].default_value = srgb('#F59A00'); b.inputs['Emission Strength'].default_value = .4
        for x in (3.2, 3.95): slab(s*x, .02, .5, .4, .1, .68, ch, r=.16, bevel=.04); slab(s*x, .02, .39, .29, .18, .7, am, r=.12, bevel=.09)

def tyre():
    scene(.62, 2.2)
    rub = mat('rub', '#1b1b1c', .7)
    slab(0, 0, .6, 2.14, .5, 0, rub, r=.16, bevel=.12)
    for i in range(-6, 7):
        for s in (-1, 1):
            o = slab(s*.15, i*.155+(.04 if s > 0 else -.02), .27, .09, .09, .47, mat('lug', '#2c2c2e', .6), r=.02, bevel=.02); o.rotation_euler.z = s*.18

def tank():
    scene(.7, 3.2)
    al = mat('al', '#C22C1A', .22, 0, 1.)
    bpy.ops.mesh.primitive_cylinder_add(radius=.34, depth=3.0, vertices=64, location=(0, 0, 0), rotation=(math.pi/2, 0, 0)); o = bpy.context.object; o.data.materials.append(al)
    b = o.modifiers.new('b', 'BEVEL'); b.width = .1; b.segments = 5; bpy.ops.object.shade_smooth()
    for y in (-.95, .95):
        bpy.ops.mesh.primitive_cylinder_add(radius=.35, depth=.16, vertices=64, location=(0, y, 0), rotation=(math.pi/2, 0, 0)); bpy.context.object.data.materials.append(mat('band', '#E8B03C', .3, .3, .5)); bpy.ops.object.shade_smooth()

for n in only:
    {'floor': floor, 'side_l': lambda: side(-1), 'side_r': lambda: side(1), 'tail': tail, 'head': head, 'cab': cab, 'tyre': tyre, 'tank': tank, 'strap': strap}[n]()
    render(f'{out}/{n}.png')
