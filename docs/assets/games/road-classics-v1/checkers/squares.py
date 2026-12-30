"""Atlas of painted wooden squares, 4x4: (r+c) even = cream, odd = bottle green. blender -b -t 3 --factory-startup -P squares.py -- <out.png>"""
import os, sys, random
from math import radians
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
out = sys.argv[sys.argv.index('--')+1]; random.seed(7)
sc = reset(size=4.0, res=640, samples=24)
bpy.data.objects['Plane'].visible_glossy = False
# one even light over the atlas, so any square can sit anywhere on the board
for o in [o for o in sc.objects if o.type == 'LIGHT']: bpy.data.objects.remove(o)
su = bpy.data.lights.new('sun', 'SUN'); su.energy = 2.6; su.angle = radians(12); su.color = (1, .97, .92)
so = bpy.data.objects.new('sun', su); sc.collection.objects.link(so); so.rotation_euler = (Vector((2.6, -3.0, -4.2))).to_track_quat('-Z', 'Y').to_euler()

def wood(name, paint, bare, lo, hi, wearing):
    """Oil paint over pine: the grain shows as relief, the paint is thin on the edges and on a few scratches."""
    m = mat(name, paint, .45, 0, .08); nt = m.node_tree; nt.nodes['Principled BSDF'].inputs['Specular IOR Level'].default_value = .25; N, L = nt.nodes.new, nt.links.new; b = nt.nodes['Principled BSDF']
    tc, mp = N('ShaderNodeTexCoord'), N('ShaderNodeMapping'); oi = N('ShaderNodeObjectInfo')
    L(tc.outputs['Object'], mp.inputs[0])
    cb = N('ShaderNodeCombineXYZ'); mul = N('ShaderNodeMath'); mul.operation = 'MULTIPLY'; mul.inputs[1].default_value = 40; L(oi.outputs['Random'], mul.inputs[0]); L(mul.outputs[0], cb.inputs[0]); L(mul.outputs[0], cb.inputs[1])
    L(cb.outputs[0], mp.inputs['Location'])
    sq = N('ShaderNodeVectorMath'); sq.operation = 'MULTIPLY'; sq.inputs[1].default_value = (.9, 17, 1); L(mp.outputs[0], sq.inputs[0])
    g = N('ShaderNodeTexNoise'); g.inputs['Scale'].default_value = 1.5; g.inputs['Detail'].default_value = 7; g.inputs['Distortion'].default_value = .6; L(sq.outputs[0], g.inputs['Vector'])
    sc2 = N('ShaderNodeVectorMath'); sc2.operation = 'MULTIPLY'; sc2.inputs[1].default_value = (2.2, 5, 1); L(mp.outputs[0], sc2.inputs[0])
    w = N('ShaderNodeTexNoise'); w.inputs['Scale'].default_value = 2.1; w.inputs['Detail'].default_value = 9; w.inputs['Roughness'].default_value = .72; L(sc2.outputs[0], w.inputs['Vector'])
    # tone: slightly lighter and darker streaks of the same paint
    tone = N('ShaderNodeValToRGB'); c = srgb(paint); e = tone.color_ramp.elements; e[0].position, e[1].position = .32, .7
    e[0].color = tuple(x*lo for x in c[:3])+(1,); e[1].color = tuple(min(1, x*hi) for x in c[:3])+(1,); L(g.outputs[0], tone.inputs[0])
    # distance to the edge of the square, plus noise = where the paint is gone
    sep = N('ShaderNodeSeparateXYZ'); L(tc.outputs['Object'], sep.inputs[0])
    def math(op, a, bb=None):
        n = N('ShaderNodeMath'); n.operation = op
        for i, v in enumerate((a, bb)):
            if v is None: continue
            if isinstance(v, (int, float)): n.inputs[i].default_value = v
            else: L(v, n.inputs[i])
        return n.outputs[0]
    edge = math('MAXIMUM', math('ABSOLUTE', sep.outputs[0]), math('ABSOLUTE', sep.outputs[1]))
    val = math('ADD', math('MULTIPLY', math('POWER', math('MULTIPLY', edge, 2.02), 14), .20), w.outputs[0])
    wr = N('ShaderNodeValToRGB'); wr.color_ramp.elements[0].position = wearing; wr.color_ramp.elements[1].position = wearing+.05; L(val, wr.inputs[0])
    mx = N('ShaderNodeMix'); mx.data_type = 'RGBA'; L(wr.outputs[0], mx.inputs[0]); L(tone.outputs[0], mx.inputs[6]); mx.inputs[7].default_value = srgb(bare)
    L(mx.outputs[2], b.inputs['Base Color'])
    bp = N('ShaderNodeBump'); bp.inputs['Strength'].default_value = .35; bp.inputs['Distance'].default_value = .02
    L(math('SUBTRACT', math('MULTIPLY', g.outputs[0], 1.), math('MULTIPLY', wr.outputs[0], .5)), bp.inputs['Height']); L(bp.outputs[0], b.inputs['Normal'])
    return m

light, darkm = wood('light', '#EFDDB2', '#A8743C', .84, 1.05, .68), wood('dark', '#07472F', '#7A6238', .74, 1.18, .69)
under = rounded(4.6, 4.6, .02, r=.02, bevel=0, material=mat('gap', '#0B0806', .9))
for r in range(4):
    for c in range(4):
        o = rounded(.988, .988, .10, r=.015, bevel=.014, material=light if (r+c) % 2 == 0 else darkm); o.location = (c-1.5, 1.5-r, 0)
render(out)
