"""Crimped bottle caps (21 flutes) seen from above. blender -b -t 3 --factory-startup -P caps.py -- <out dir> red,cream,redK,creamK [cover]
With "cover": 320 px, cropped to the cap and without the shadow on the ground, for the games page (cover-1 red king, cover-2 cream, cover-3 red)."""
import os, sys
KIT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kit'); sys.path.insert(0, KIT)
from studio import *
import bmesh
from math import sin, cos, pi, radians
out, only = sys.argv[sys.argv.index('--')+1], sys.argv[sys.argv.index('--')+2].split(','); cover = 'cover' in sys.argv
RED, CREAM, GREEN = '#C4200F', '#F6E7C2', '#0E6B45'

# profile from the centre outwards: radius, height, flute depth, paint zone
PROFILE = [(0.0, .176, 0, 'top')] + [(.285*i/6, .176-.012*(i/6)**2, 0, 'top') for i in range(1, 7)] + [
    (.292, .1636, 0, 'line'), (.312, .1622, 0, 'line'), (.318, .1618, 0, 'top'), (.338, .160, .0, 'top'), (.352, .1565, .001, 'top'),
    (.364, .149, .003, 'skirt'), (.374, .137, .006, 'skirt'), (.383, .120, .010, 'skirt'), (.392, .100, .0145, 'skirt'), (.402, .078, .019, 'skirt'),
    (.413, .054, .0225, 'skirt'), (.424, .032, .025, 'skirt'), (.433, .016, .026, 'skirt'), (.438, .006, .026, 'lip'), (.436, .001, .026, 'lip')]

def cap(mats, lift=0.):
    seg, me, bm = 21*18, bpy.data.meshes.new('cap'), bmesh.new()
    names = list(mats); [me.materials.append(mats[n]) for n in names]
    rings = [[bm.verts.new((0, 0, PROFILE[0][1]))]]
    for r, z, amp, _ in PROFILE[1:]:
        ring = []
        for i in range(seg):
            a = 2*pi*i/seg; w = cos(21*a); w = math.copysign(abs(w)**.75, w)     # round ridge, tight dent
            rr = r + amp*w; ring.append(bm.verts.new((rr*cos(a), rr*sin(a), z + amp*.55*w*(1 if z > .02 else 0))))
        rings.append(ring)
    for k in range(1, len(rings)):
        m = names.index(PROFILE[k][3])
        for i in range(seg):
            j = (i+1) % seg
            f = bm.faces.new((rings[0][0], rings[1][i], rings[1][j]) if k == 1 else (rings[k-1][i], rings[k][i], rings[k][j], rings[k-1][j]))
            f.material_index = m; f.smooth = True
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces); bm.to_mesh(me); bm.free()
    o = bpy.data.objects.new('cap', me); bpy.context.scene.collection.objects.link(o); o.location.z = lift; return o

def flat(pts, z, h, bevel, material, grow=0.):
    """Raised plate with the outline pts (closed polygon)."""
    cu = bpy.data.curves.new('s', 'CURVE'); cu.dimensions = '2D'; cu.fill_mode = 'BOTH'; cu.extrude = h; cu.bevel_depth = bevel; cu.bevel_resolution = 3; cu.offset = grow-bevel
    sp = cu.splines.new('POLY'); sp.points.add(len(pts)-1); sp.use_cyclic_u = True
    for p, (x, y) in zip(sp.points, pts): p.co = (x, y, 0, 1)
    o = bpy.data.objects.new('s', cu); bpy.context.scene.collection.objects.link(o); o.location.z = z; cu.materials.append(material); return o

def flower(R, cx, cy, z, h, petal, petal2, heart, n=8, swirl=14, fat=1.12):
    """Painted flower: n raised brush petals with a ROUND tip, two colours in turn, and a round heart.
    The round tips and the turn of the petals keep it far from any star."""
    for i in range(n):
        a0 = pi/2 - i*2*pi/n; big = i % 2 == 0; r0, r1 = R*.20, R*(1. if big else .95); wide = 2*pi*R*.70/n*fat*(1.05 if big else .95)/2
        def at(t, side):
            # t runs along the petal, from the heart to the tip; the width follows a brush mark that swells and ends round
            w = wide*(t/.66)**.9 if t < .66 else wide*max(0, 1-((t-.66)/.34)**2)**.5
            r = r0+(r1-r0)*t; a = a0-radians(swirl)*(t-.66); return (cx+r*cos(a)-side*w*sin(a), cy+r*sin(a)+side*w*cos(a))
        ts = [.02+.64*k/14 for k in range(15)] + [.66+.34*sin(k*pi/2/14) for k in range(1, 15)]
        pts = [at(t, -1) for t in ts] + [at(t, 1) for t in ts[-2::-1]]
        m = at(.66, 0); dome(pts, m[0], m[1], z, h, petal if big else petal2)
    c = [(cx+R*.25*cos(2*pi*k/40), cy+R*.25*sin(2*pi*k/40)) for k in range(40)]; dome(c, cx, cy, z, h*1.25, heart)

def drop_pts(R, cx, cy, n=72):
    # round belly with a tip: classic drop outline
    pts = []
    for i in range(n):
        t = 2*pi*i/n; pts.append((cx + R*.80*sin(t)*sin(t/2)**1.25*1.18, cy + R*(cos(t)*1.0) - R*.02))
    return pts

def dome(pts, cx, cy, z, h, material, steps=9):
    me, bm = bpy.data.meshes.new('dome'), bmesh.new(); rings = []
    for k in range(steps):
        s = 1 - k/steps; zz = z + h*(1 - s**3.2)**.8
        rings.append([bm.verts.new((cx+(x-cx)*s, cy+(y-cy)*s, zz)) for x, y in pts])
    c = bm.verts.new((cx, cy, z+h)); n = len(pts)
    for k in range(steps-1):
        for i in range(n): j = (i+1) % n; bm.faces.new((rings[k][i], rings[k][j], rings[k+1][j], rings[k+1][i])).smooth = True
    for i in range(n): bm.faces.new((rings[-1][i], rings[-1][(i+1) % n], c)).smooth = True
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces); bm.to_mesh(me); bm.free(); me.materials.append(material)
    o = bpy.data.objects.new('dome', me); bpy.context.scene.collection.objects.link(o); return o

def crown_pts(w, h, cx, cy, side=(.5, .22)):
    # base, side points, three peaks; y grows up
    a, b = side; p = [(-.44, -.5), (-a, b), (-.27, -.06), (0, .5), (.27, -.06), (a, b), (.44, -.5)]
    return [(cx+x*w, cy+y*h) for x, y in p][::-1]

def ball(x, y, z, r, material):
    bpy.ops.mesh.primitive_uv_sphere_add(radius=r, location=(x, y, z), segments=24, ring_count=12); o = bpy.context.object; o.data.materials.append(material); bpy.ops.object.shade_smooth()

for k in ('red', 'cream', 'redK', 'creamK'):
    if k not in only: continue
    sc = reset(size=.932, res=320, samples=48, shadow=False) if cover else reset(size=1.12, res=288, samples=32)
    if not cover: bpy.data.objects['Plane'].visible_glossy = False          # the enamel must not mirror the white shadow plane
    # soft box that only shows as a reflection on the domed enamel
    l = bpy.data.lights.new('box', 'AREA'); l.shape = 'RECTANGLE'; l.size = 1.0; l.size_y = .5; l.energy = 26
    b = bpy.data.objects.new('box', l); sc.collection.objects.link(b); b.location = (-.95, 1.05, 6); b.visible_diffuse = False; b.visible_shadow = False
    b.rotation_euler = (Vector((0, 0, 0)) - b.location).to_track_quat('-Z', 'Y').to_euler()
    king, red = k.endswith('K'), k.startswith('red')
    base, ink = (RED, CREAM) if red else (CREAM, GREEN)
    gold = mat('gold', '#FBC037', .26, .4, .5); rim = mat('rim', '#FFC23C', .3, .35, .5); paint = mat('paint', base, .22, 0, 1.); side = mat('side', base, .3, 0, .6); prn = mat('print', ink, .3, 0, .8)
    tin = mat('tin', '#D9D2C4', .35, .6); dk = mat('dark', '#3A1406', .5); sun = mat('sun', '#FFC22E', .3, 0, .8)
    cap({'top': paint, 'line': gold if king else prn, 'skirt': rim if king else side, 'lip': rim if king else tin})
    z = .1655
    if not king:
        if red: flower(.258, 0, 0, z, .034, prn, sun, sun)
        else: dome(drop_pts(.205, 0, -.005), 0, -.05, z, .036, prn)
    else:
        flat(crown_pts(.40, .275, 0, .072, side=(.475, .16)), z, .006, .004, dk, grow=.022)    # dark outline; low side points, so no spike shows
        flat(crown_pts(.40, .275, 0, .072), z+.014, .012, .019, gold)
        for x, y in ((-.202, .136), (0, .217), (.202, .136)): ball(x, y, z-.004, .049, dk); ball(x, y, z+.028, .036, gold)
        rounded(.343, .050, .03, r=.02, bevel=.014, z=z+.022, material=gold).location.y = -.048     # band of the crown
        if red: flower(.098, 0, -.187, z, .024, prn, prn, sun)
        else: dome(drop_pts(.094, 0, -.183), 0, -.20, z, .024, prn)
    render(f'{out}/' + ({'redK': 'cover-1', 'cream': 'cover-2', 'red': 'cover-3', 'creamK': 'cover-4'}[k] if cover else k) + '.png')
