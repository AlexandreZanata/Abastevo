"""Contract for the app-owned directional marker in the SDK asset overlay."""
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
ASSETS = ROOT / 'app/src/main/assets/symbols/default'


class NavigationVehicleTest(unittest.TestCase):
    def test_vehicle_has_a_consistent_textured_triangle_mesh(self):
        for name in ('arrow.obj', 'arrow_shadow.obj'):
            lines = (ASSETS / name).read_text().splitlines()
            vertices = [tuple(map(float, x.split()[1:])) for x in lines if x.startswith('v ')]
            uv = [tuple(map(float, x.split()[1:])) for x in lines if x.startswith('vt ')]
            self.assertTrue(all(len(v) == 3 and max(map(abs, v)) <= 2.5 for v in vertices))
            self.assertTrue(all(len(p) == 2 and all(0 <= n <= 1 for n in p) for p in uv))
            faces = [x.split()[1:] for x in lines if x.startswith('f ')]
            self.assertGreaterEqual(len(faces), 12)
            for face in faces:
                self.assertEqual(len(face), 3)
                self.assertEqual(len(set(face)), 3)
                for item in face:
                    if name == 'arrow.obj':
                        v, t = map(int, item.split('/'))
                        self.assertTrue(1 <= v <= len(vertices) and 1 <= t <= len(uv))
                    else:
                        self.assertNotIn('/', item)
                        self.assertTrue(1 <= int(item) <= len(vertices))
            if name == 'arrow.obj':
                self.assertGreater(max(v[2] for v in vertices) - min(v[2] for v in vertices), .5)
                self.assertGreaterEqual(len(uv), 8)
                self.assertTrue(any(v[2] == 0 and abs(v[0]) > 1 for v in vertices))
            else:
                # CoMaps 4587b8ad reuses the textured render state in the
                # Vulkan shadow/outline shaders, which have no sampler.
                self.assertEqual(uv, [])
                self.assertTrue(all(v[2] == 0 for v in vertices))
        self.assertEqual((ASSETS / 'arrow-texture.png').read_bytes()[:8], b'\x89PNG\r\n\x1a\n')

    def test_vehicle_assets_are_reproducible(self):
        with tempfile.TemporaryDirectory() as tmp:
            subprocess.run([sys.executable, str(ROOT / 'scripts/maps/navigation_vehicle.py'), tmp], check=True)
            for name in ('arrow.obj', 'arrow_shadow.obj', 'arrow-texture.png'):
                self.assertEqual((Path(tmp) / name).read_bytes(), (ASSETS / name).read_bytes())
