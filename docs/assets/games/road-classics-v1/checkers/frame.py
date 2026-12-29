"""Painted wooden moulding around the 8x8 board, transparent middle. blender ... -P frame.py -- <out.png> <paint> <outer edge>
Used for this picture: -- frame.png '#B3261A' '#7A1C12'
Units: 1 = one cell (46 dp). The moulding is 14 dp wide; the picture shows 424 dp."""
import os, sys
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
import bmesh
from math import radians, pi
out, paint, outer = sys.argv[sys.argv.index('--')+1:][:3]
# no shadow in the sprite: it would be cut at the border of the picture. index.html draws it (box-shadow of the same size).
sc = reset(size=424/46, res=1113, samples=int(os.environ.get('SAMPLES', 10)), shadow=False)
for o in [o for o in sc.objects if o.type == 'LIGHT']: bpy.data.objects.remove(o)
su = bpy.data.lights.new('sun', 'SUN'); su.energy = 2.6; su.angle = radians(14); su.color = (1, .97, .92)
so = bpy.data.objects.new('sun', su); sc.collection.objects.link(so); so.rotation_euler = (Vector((2.6, -3.0, -4.2))).to_track_quat('-Z', 'Y').to_euler()

def enamel(name, c, chip):
    m = mat(name, c, .3, 0, .6); nt = m.node_tree; N, L = nt.nodes.new, nt.links.new; b = nt.nodes['Principled BSDF']
    t = N('ShaderNodeTexCoord'); n = N('ShaderNodeTexNoise'); n.inputs['Scale'].default_value = 5; n.inputs['Detail'].default_value = 9; n.inputs['Roughness'].default_value = .75
    L(t.outputs['Object'], n.inputs['Vector']); r = N('ShaderNodeValToRGB'); r.color_ramp.elements[0].position = chip; r.color_ramp.elements[1].position = chip+.02; L(n.outputs[0], r.inputs[0])
    mx = N('ShaderNodeMix'); mx.data_type = 'RGBA'; L(r.outputs[0], mx.inputs[0]); mx.inputs[6].default_value = srgb(c); mx.inputs[7].default_value = srgb('#6E4A26'); L(mx.outputs[2], b.inputs['Base Color']); return m
M = {'lip': enamel('lip', '#1A120C', .70), 'band': enamel('band', paint, .73), 'line': enamel('line', '#F7EBCF', .72), 'edge': enamel('edge', outer, .74)}
P = [(0, .0, 'lip'), (0, .15, 'lip'), (.012, .17, 'lip'), (.034, .17, 'lip'), (.044, .155, 'lip'), (.052, .19, 'line'), (.06, .20, 'line'), (.082, .20, 'line'), (.086, .20, 'band'),
     (.232, .20, 'band'), (.236, .20, 'line'), (.254, .198, 'line'), (.262, .194, 'edge'), (.284, .178, 'edge'), (.298, .15, 'edge'), (.304, .11, 'edge'), (.304, 0, 'edge')]
me, bm = bpy.data.meshes.new('f'), bmesh.new(); ks = list(M); [me.materials.append(M[k]) for k in ks]; rings = []
for d, z, _ in P:
    h = 4+d; rings.append([bm.verts.new((x*h, y*h, z)) for x, y in ((-1, -1), (1, -1), (1, 1), (-1, 1))])
for a in range(1, len(P)):
    for i in range(4):
        j = (i+1) % 4; bm.faces.new((rings[a-1][i], rings[a][i], rings[a][j], rings[a-1][j])).material_index = ks.index(P[a][2])
bmesh.ops.recalc_face_normals(bm, faces=bm.faces); bm.to_mesh(me); bm.free()
o = bpy.data.objects.new('f', me); sc.collection.objects.link(o)

def plate(pts, z, h, bevel, material):
    cu = bpy.data.curves.new('s', 'CURVE'); cu.dimensions = '2D'; cu.fill_mode = 'BOTH'; cu.extrude = h; cu.bevel_depth = bevel; cu.bevel_resolution = 2; cu.offset = -bevel
    sp = cu.splines.new('POLY'); sp.points.add(len(pts)-1); sp.use_cyclic_u = True
    for p, (x, y) in zip(sp.points, pts): p.co = (x, y, 0, 1)
    b = bpy.data.objects.new('s', cu); sc.collection.objects.link(b); b.location.z = z; cu.materials.append(material); return b
def around(x, y): return [(x, y), (-y, x), (-x, -y), (y, -x)]
# brass corner plates with slotted screws. A wide soft light over each corner only shows in the metal: it gives the slope of light.
def brushed(name, c, rough, bump):
    m = mat(name, c, rough, .6, .35); nt = m.node_tree; N, L = nt.nodes.new, nt.links.new
    t, v, n, b = N('ShaderNodeTexCoord'), N('ShaderNodeVectorMath'), N('ShaderNodeTexNoise'), N('ShaderNodeBump')
    v.operation = 'MULTIPLY'; v.inputs[1].default_value = (3, 3, 3); L(t.outputs['Object'], v.inputs[0]); L(v.outputs[0], n.inputs['Vector']); n.inputs['Scale'].default_value = 1.6; n.inputs['Detail'].default_value = 3
    b.inputs['Strength'].default_value = bump; b.inputs['Distance'].default_value = .05; L(n.outputs[0], b.inputs['Height']); L(b.outputs[0], nt.nodes['Principled BSDF'].inputs['Normal']); return m
brass, screw, slot = brushed('brass', '#EDAE3E', .3, .2), mat('screw', '#FFE08A', .24, .45, .5), mat('slot', '#4A3008', .6); H, I, E_ = 4.268, 4.046, 3.42
for sx in (-1, 1):
    for sy in (-1, 1):
        l = bpy.data.lights.new('glow', 'AREA'); l.size = .8; l.energy = 11; l.color = (1, .86, .74); g = bpy.data.objects.new('glow', l); sc.collection.objects.link(g)
        g.location = (sx*3.95-.42, sy*3.95+.42, 2.6); g.visible_diffuse = False; g.visible_shadow = False
        g.rotation_euler = (Vector((sx*4.1, sy*4.1, 0)) - g.location).to_track_quat('-Z', 'Y').to_euler()
metal = bpy.data.collections.new('metal')          # only the metal receives the glow, the paint keeps its colour
for g in [o for o in sc.objects if o.name.startswith('glow')]: g.light_linking.receiver_collection = metal
turn = iter((35, -20, 70, 10, 55, -40, 25, -65, 80, -10, 45, -30))
for q in range(4):
    metal.objects.link(plate([around(*p)[q] for p in [(H, H), (H, E_), ((H+I)/2, E_-.13), (I, E_), (I, I), (E_, I), (E_-.13, (H+I)/2), (E_, H)]], .212, .020, .028, brass))
    for p in ((4.157, 4.157), (4.157, 3.56), (3.56, 4.157)):
        x, y = around(*p)[q]; bpy.ops.mesh.primitive_uv_sphere_add(radius=.060, location=(x, y, .255), segments=28, ring_count=14); s = bpy.context.object; s.scale.z = .55; metal.objects.link(s); s.data.materials.append(screw); bpy.ops.object.shade_smooth()
        b = rounded(.092, .020, .012, r=.006, bevel=0, z=.281, material=slot); b.location.x, b.location.y = x, y; b.rotation_euler.z = radians(next(turn))
render(out)
