"""What the builder and the verifier of the map engine refuse.

The archives are synthetic. Two small programs stand for javap and
llvm-readelf: they print the text that an entry of the archive carries, in the
form of the real tools.
"""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

REPO = Path(__file__).resolve().parents[2]
VERIFY = REPO / 'scripts/maps/verify-comaps-aar.py'
BUILD = REPO / 'scripts/maps/build-comaps-aar.sh'
PATCHES = REPO / 'maps/engine/upstream'
NDK = 'toolchains/llvm/prebuilt/linux-x86_64/bin/llvm-readelf'

MANIFEST = ('<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="app.organicmaps.sdk">'
            '<uses-sdk android:minSdkVersion="{}"/></manifest>')
RELEASE = 'public final class app.organicmaps.sdk.BuildConfig {\n  public static final boolean DEBUG = false;\n}\n'
LOAD = '  LOAD           0x000000 0x0000000000000000 0x0000000000000000 0x1b2c4 0x1b2c4 R   {}\n'
HEADERS = 'Program Headers:\n  Type           Offset   VirtAddr           PhysAddr           FileSiz MemSiz  Flg Align\n'
TEXT = '  [12] .text             PROGBITS        0000000000012340 012340 0089c4 00  AX  0   0 16\n'


def library(align='0x4000', sections=TEXT, second=None):
    loads = LOAD.format(align) + (LOAD.format(second) if second else '')
    return f'{HEADERS}{loads}@@{sections}'


class Workspace(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)

    def tool(self, path, code):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(f'#!{sys.executable}\nimport sys\n{code}')
        path.chmod(0o755)


class VerifierTest(Workspace):
    def setUp(self):
        super().setUp()
        self.out = self.root / 'out'
        self.tool(self.root / 'jdk/bin/javap', 'print(open(sys.argv[sys.argv.index("-classpath") + 1]).read())\n')
        self.tool(self.root / 'ndk' / NDK,
                  'headers, sections = open(sys.argv[2]).read().split("@@")\n'
                  'print({"-lW": headers, "-SW": sections}[sys.argv[1]])\n')

    def verify(self, abi='arm64-v8a', sdk='26', config=RELEASE, native=None, extra=None):
        native = {f'{abi}/liborganicmaps.so': library()} if native is None else native
        aar = self.root / 'sdk-release.aar'
        with zipfile.ZipFile(aar, 'w') as z:
            z.writestr('AndroidManifest.xml', MANIFEST.format(sdk))
            z.writestr('classes.jar', config)
            for name, text in native.items():
                z.writestr('jni/' + name, text)
            for name, text in (extra or {}).items():
                z.writestr(name, text)
        return subprocess.run(
            [sys.executable, '-B', str(VERIFY), '--raw-build-input', '--aar', str(aar), '--abi', abi,
             '--ndk', str(self.root / 'ndk'), '--output', str(self.out)],
            capture_output=True, text=True, env={**os.environ, 'JAVA_HOME': str(self.root / 'jdk')})

    def refused(self, reason, **case):
        result = self.verify(**case)
        self.assertEqual(1, result.returncode, result.stdout)
        self.assertIn(reason, result.stderr)
        self.assertFalse(self.out.exists())
        self.assertEqual([], [p.name for p in self.root.glob('.comaps-release-*')])

    def test_a_release_build_is_published_with_what_was_measured(self):
        result = self.verify(native={'arm64-v8a/liborganicmaps.so': library(second='0x10000'),
                                     'arm64-v8a/libc++_shared.so': library()})
        self.assertEqual(0, result.returncode, result.stderr)
        report = json.loads((self.out / 'build.json').read_text())
        self.assertEqual((26, 'arm64-v8a', False), (report['min_sdk'], report['abi'], report['java_debug']))
        for entry in report['native']:
            content = (self.out / entry['path']).read_bytes()
            self.assertEqual(len(content), entry['bytes'])
            self.assertEqual(hashlib.sha256(content).hexdigest(), entry['sha256'])
        self.assertEqual({'jni/arm64-v8a/liborganicmaps.so': [16384, 65536], 'jni/arm64-v8a/libc++_shared.so': [16384]},
                         {e['path']: e['load_alignments'] for e in report['native']})
        # A static check is not an acceptance of the engine.
        for gate in ('engine_gate', 'runtime_16kb_acceptance'):
            self.assertEqual('NOT_EVALUATED_BY_STATIC_BUILDER', report[gate])
        self.assertEqual('NOT_RUN', report['resource_admission'])

    def test_debug_classes_are_refused(self):
        self.refused('debug or unknown Java classes', config=RELEASE.replace('false', 'true'))
        self.refused('debug or unknown Java classes', config='public final class Other {}')

    def test_another_min_sdk_is_refused(self):
        for sdk in ('21', '27'):
            self.refused('minSdk 26', sdk=sdk)

    def test_another_abi_is_refused(self):
        core = {'arm64-v8a/liborganicmaps.so': library()}
        self.refused('native ABI', native={})
        self.refused('native ABI', native={'x86_64/liborganicmaps.so': library()})
        self.refused('native ABI', native={**core, 'x86_64/liborganicmaps.so': library()})
        self.refused('native core missing', native={'arm64-v8a/libother.so': library()})
        self.refused('Qt runtime', native={**core, 'arm64-v8a/libQt6Core.so': library()})

    def test_a_segment_below_16_kb_is_refused_on_64_bits(self):
        for native in (library('0x1000'), library('0x4000', second='0x1000'), f'{HEADERS}@@{TEXT}'):
            self.refused('16 KB', native={'arm64-v8a/liborganicmaps.so': native})
        result = self.verify(abi='armeabi-v7a', native={'armeabi-v7a/liborganicmaps.so': library('0x1000')})
        self.assertEqual(0, result.returncode, result.stderr)

    def test_a_library_with_symbols_is_refused(self):
        for name in ('.symtab ', '.debug_info '):
            row = TEXT.replace('.text ', name)
            self.refused('unstripped', native={'arm64-v8a/liborganicmaps.so': library(sections=TEXT + row)})

    def test_an_entry_outside_the_archive_is_refused(self):
        self.refused('unsafe AAR entry', extra={'../outside': 'x'})
        self.assertFalse((self.root / 'outside').exists())

    def test_an_earlier_candidate_is_never_replaced(self):
        self.out.mkdir()
        (self.out / 'kept').write_text('earlier candidate')
        for config in (RELEASE, RELEASE.replace('false', 'true')):
            result = self.verify(config=config)
            self.assertEqual(1, result.returncode)
            self.assertIn('output exists', result.stderr)
            self.assertEqual(['kept'], [p.name for p in self.out.iterdir()])


class BuilderTest(Workspace):
    def build(self, source, output):
        return subprocess.run(['bash', str(BUILD), '--source', str(source), '--sdk', str(self.root), '--output', str(output)],
                              capture_output=True, text=True, env={k: v for k, v in os.environ.items() if not k.startswith('GIT_')})

    def test_only_the_pinned_source_is_built(self):
        source = self.root / 'source'
        git = ['git', '-C', str(source), '-c', 'user.name=synthetic', '-c', 'user.email=synthetic@example.invalid']
        subprocess.run(['git', 'init', '-q', str(source)], check=True)
        subprocess.run([*git, 'commit', '-q', '--allow-empty', '-m', 'another revision'], check=True)
        result = self.build(source, self.root / 'out')
        self.assertEqual(2, result.returncode)
        self.assertIn('Wrong CoMaps source revision', result.stderr)
        self.assertFalse((self.root / 'out').exists())

    def test_an_earlier_output_stops_the_build(self):
        (self.root / 'out').mkdir()
        result = self.build(self.root, self.root / 'out')
        self.assertEqual(2, result.returncode)
        self.assertIn('Output already exists', result.stderr)

    def test_the_archive_is_the_one_of_the_release_task(self):
        script = BUILD.read_text()
        tasks = re.findall(r'\./gradlew (.*)', script)
        self.assertEqual(1, len(tasks))
        self.assertEqual([':sdk:assembleRelease'], re.findall(r'(?<!\S):\S+', tasks[0]))
        self.assertIn('-PpropMinSdkVersion=26', tasks[0])
        self.assertEqual(['sdk-release.aar'], re.findall(r'outputs/aar/(\S+?)"', script))
        # The pin of the builder and the one that the report names are the same.
        pin = re.search(r'^pin=([0-9a-f]{40})$', script, re.M).group(1)
        self.assertIn(f'"upstream_sha": "{pin}"', VERIFY.read_text())


def before(patch):
    """The smallest files on which a patch applies: its old lines, in place.

    A hunk that ends in an added line belongs to the end of its file.
    """
    files, ends, name, line = {}, set(), None, 0
    for text in patch.read_text().splitlines():
        if text.startswith('--- '):
            name = text[6:] if text.startswith('--- a/') else None
        elif match := re.match(r'@@ -(\d+)', text):
            line = int(match.group(1))
        elif name and text[:1] in (' ', '-') or name and text == '':
            lines = files.setdefault(name, [])
            lines += ['// unrelated'] * (line - 1 - len(lines))
            lines.append(text[1:])
            line += 1
            ends.discard(name)
        elif name and text.startswith('+') and not text.startswith('+++ '):
            ends.add(name)
    return {name: '\n'.join(lines + ['// unrelated'] * (0 if name in ends else 5)) + '\n' for name, lines in files.items()}


class LinkerTest(Workspace):
    def git(self, *arguments):
        return subprocess.run(['git', 'apply', *arguments], cwd=self.root, capture_output=True, text=True,
                              env={**os.environ, 'GIT_CEILING_DIRECTORIES': str(self.root.parent)})

    def test_every_patch_of_the_build_applies_and_is_recognised_afterwards(self):
        names = re.findall(r'maps/engine/upstream/(\S+\.patch)', BUILD.read_text())
        self.assertEqual(sorted(p.name for p in PATCHES.glob('*.patch')), sorted(names))
        for name in names:
            with self.subTest(name):
                for path in list(self.root.iterdir()):
                    shutil.rmtree(path) if path.is_dir() else path.unlink()
                for file, text in before(PATCHES / name).items():
                    (self.root / file).parent.mkdir(parents=True, exist_ok=True)
                    (self.root / file).write_text(text)
                patch = str(PATCHES / name)
                first = self.git(patch)
                self.assertEqual(0, first.returncode, first.stderr)
                self.assertNotEqual(0, self.git('--check', patch).returncode)
                self.assertEqual(0, self.git('--reverse', '--check', patch).returncode)

    def configure(self, *definitions):
        """What the patched source asks of the linker, answered by CMake."""
        source = self.root / 'source'
        if not source.exists():
            source.mkdir()
            patch = (PATCHES / 'ndk-r28-lld.patch').read_text()
            new = patch.split('+++ b/cmake/AbastevoAndroidLld.cmake\n')[1].splitlines()[1:]
            (source / 'lld.cmake').write_text('\n'.join(line[1:] for line in new) + '\n')
            (source / 'CMakeLists.txt').write_text(
                'cmake_minimum_required(VERSION 3.22.1)\nproject(synthetic LANGUAGES NONE)\n'
                # What CMake 3.22 prepares for Clang when it does not know the NDK.
                'foreach(language C CXX)\n'
                '  set(CMAKE_${language}_LINK_OPTIONS_IPO "-flto=thin" "-fuse-ld=gold")\nendforeach()\n'
                'include(lld.cmake)\nget_directory_property(options LINK_OPTIONS)\n'
                'message(STATUS "C=${CMAKE_C_LINK_OPTIONS_IPO} CXX=${CMAKE_CXX_LINK_OPTIONS_IPO} LINK=${options}")\n')
        build = tempfile.mkdtemp(dir=self.root)
        result = subprocess.run(['cmake', '-S', str(source), '-B', build, *(f'-D{d}' for d in definitions)],
                                capture_output=True, text=True)
        self.assertEqual(0, result.returncode, result.stderr)
        return re.search(r'C=(\S*) CXX=(\S*) LINK=(\S*)', result.stdout).groups()

    @unittest.skipUnless(shutil.which('cmake') or os.environ.get('CI'), 'cmake is not installed')
    def test_the_source_fix_removes_gold_and_keeps_thin_lto(self):
        modern = ('ANDROID=1', 'ANDROID_NDK_MAJOR=28')
        self.assertEqual(('-flto=thin', '-flto=thin', 'LINKER:--strip-all'),
                         self.configure(*modern, 'CMAKE_BUILD_TYPE=Release'))
        self.assertEqual(('-flto=thin', '-flto=thin', ''), self.configure(*modern, 'CMAKE_BUILD_TYPE=Debug'))
        # Without the fix the options of CMake stay, as on a host.
        old = '-flto=thin;-fuse-ld=gold'
        self.assertEqual((old, old, ''), self.configure('CMAKE_BUILD_TYPE=Release'))

    def test_the_patch_asks_for_lld_and_16_kb_and_nothing_turns_lto_off(self):
        added = [line[1:] for line in (PATCHES / 'ndk-r28-lld.patch').read_text().splitlines()
                 if line.startswith('+') and not line.startswith('+++')]
        text = '\n'.join(added)
        for option in ('"-DANDROID_LD=lld"', '-fuse-ld=lld -Wl,-z,max-page-size=16384',
                       'target_link_options(${PROJECT_NAME} PRIVATE "-fuse-ld=lld")', 'include(cmake/AbastevoAndroidLld.cmake)'):
            self.assertIn(option, text)
        self.assertNotRegex(text, r'(?i)fno-lto|INTERPROCEDURAL_OPTIMIZATION\w*\s+(OFF|FALSE|0)|set\(CMAKE_\w*_IPO')
        # Only sources are patched, never a file that CMake writes.
        for patch in PATCHES.glob('*.patch'):
            self.assertNotRegex(patch.read_text(), r'(?m)^\+\+\+ b/.*(\.ninja|CMakeCache\.txt)$')
        self.assertNotIn('ninja', BUILD.read_text().lower())


if __name__ == '__main__':
    unittest.main()
