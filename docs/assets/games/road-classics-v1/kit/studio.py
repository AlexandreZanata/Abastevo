"""Blender helpers for the game pieces: top view, transparent film, one light set for every game.
Use:  blender -b -t 4 --factory-startup -P my_piece.py -- <args>
      sys.path.insert(0, KIT); from studio import *
Unit: 1 = one cell of the board. Camera looks straight down (-Z); up on the picture is +Y.
"""
import bpy, math, os
from mathutils import Vector

def srgb(h, a=1.0):
    h = h.lstrip('#'); c = [int(h[i:i+2], 16)/255 for i in (0, 2, 4)]
    return tuple((x/12.92 if x <= .04045 else ((x+.055)/1.055)**2.4) for x in c) + (a,)

def reset(size=1.0, res=256, samples=48, tilt=0.0, shadow=True):
    """size: units shown by the camera; tilt in degrees (0 = straight down)."""
    bpy.ops.wm.read_factory_settings(use_empty=True)
    sc = bpy.context.scene
    sc.render.engine = 'CYCLES'; sc.cycles.device = 'CPU'
    sc.cycles.samples = samples; sc.cycles.use_denoising = True
    try: sc.cycles.denoiser = 'OPENIMAGEDENOISE'
    except Exception: pass
    sc.render.film_transparent = True
    sc.render.resolution_x = sc.render.resolution_y = res
    sc.render.image_settings.file_format = 'PNG'; sc.render.image_settings.color_mode = 'RGBA'
    sc.view_settings.view_transform = 'Standard'
    w = bpy.data.worlds.new('w'); sc.world = w; w.use_nodes = True
    bg = w.node_tree.nodes['Background']; bg.inputs[0].default_value = (1, .97, .92, 1); bg.inputs[1].default_value = .55
    # Reflections see a darker world, so dark enamel stays deep instead of turning gray.
    nt = w.node_tree; lp = nt.nodes.new('ShaderNodeLightPath'); mx = nt.nodes.new('ShaderNodeMix'); mx.data_type = 'FLOAT'
    mx.inputs[2].default_value = .55; mx.inputs[3].default_value = .06
    nt.links.new(lp.outputs['Is Glossy Ray'], mx.inputs[0]); nt.links.new(mx.outputs[0], bg.inputs[1])
    cam = bpy.data.cameras.new('c'); cam.type = 'ORTHO'; cam.ortho_scale = size
    co = bpy.data.objects.new('c', cam); sc.collection.objects.link(co)
    t = math.radians(tilt); co.location = (0, -math.sin(t)*10, math.cos(t)*10); co.rotation_euler = (t, 0, 0); sc.camera = co
    def area(loc, sz, e, col=(1, 1, 1)):
        l = bpy.data.lights.new('l', 'AREA'); l.size = sz; l.energy = e; l.color = col
        o = bpy.data.objects.new('l', l); sc.collection.objects.link(o); o.location = loc
        o.rotation_euler = (Vector((0, 0, 0)) - Vector(loc)).to_track_quat('-Z', 'Y').to_euler(); return o
    area((-2.6, 3.0, 4.2), 1.6, 190, (1, .96, .9))    # key: upper left, warm
    area((3.2, -1.5, 3.2), 2.5, 28, (.86, .93, 1))    # fill: lower right, cool
    if shadow:
        bpy.ops.mesh.primitive_plane_add(size=40, location=(0, 0, 0)); p = bpy.context.object; p.is_shadow_catcher = True
    return sc

def mat(name, color, rough=.35, metal=0., coat=0., bump=None):
    m = bpy.data.materials.new(name); m.use_nodes = True; b = m.node_tree.nodes['Principled BSDF']
    b.inputs['Base Color'].default_value = srgb(color) if isinstance(color, str) else color
    b.inputs['Roughness'].default_value = rough; b.inputs['Metallic'].default_value = metal
    b.inputs['Coat Weight'].default_value = coat; b.inputs['Coat Roughness'].default_value = .08
    return m

def rounded(w, h, d, r=.08, bevel=.03, z=0., material=None, seg=6):
    """Slab w x h x d with round corners (r) and a soft bevel; its base sits at z."""
    import bmesh
    me = bpy.data.meshes.new('slab'); bm = bmesh.new(); vs = []
    for cx, cy, a0 in ((w/2-r, h/2-r, 0), (-w/2+r, h/2-r, 90), (-w/2+r, -h/2+r, 180), (w/2-r, -h/2+r, 270)):
        for i in range(9):
            a = math.radians(a0 + 90*i/8); vs.append(bm.verts.new((cx+r*math.cos(a), cy+r*math.sin(a), 0)))
    f = bm.faces.new(vs); e = bmesh.ops.extrude_face_region(bm, geom=[f])
    bmesh.ops.translate(bm, vec=(0, 0, d), verts=[v for v in e['geom'] if isinstance(v, bmesh.types.BMVert)])
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces); bm.to_mesh(me); bm.free()
    o = bpy.data.objects.new('slab', me); bpy.context.scene.collection.objects.link(o); o.location.z = z
    if bevel:
        b = o.modifiers.new('b', 'BEVEL'); b.width = bevel; b.segments = seg; b.limit_method = 'ANGLE'; b.angle_limit = math.radians(50)
    for p in me.polygons: p.use_smooth = True
    try:
        n = o.modifiers.new('wn', 'WEIGHTED_NORMAL'); n.keep_sharp = False
    except Exception: pass
    if material: me.materials.append(material)
    return o

def render(path):
    bpy.context.scene.render.filepath = path; bpy.ops.render.render(write_still=True); print('ok', path)
