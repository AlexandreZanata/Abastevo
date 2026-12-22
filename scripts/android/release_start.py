#!/usr/bin/env python3
"""Start the minified release build on a connected phone and pass its first screens.

    python3 scripts/android/release_start.py app/build/outputs/apk/release/app-release-unsigned.apk

R8 changes only the release build, so a class that it removed breaks only the build that reaches the store. The APK gets
a key that exists only for this run. It must never be installed over an app from the store: the package is refused when
the phone has it already.
"""
from pathlib import Path
import os
import re
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ElementTree

ROOT = Path(__file__).resolve().parents[2]
PACKAGE = 'com.anpfuel.app'
SDK = Path(os.environ.get('ANDROID_HOME', ''))


def adb(*command):
    done = subprocess.run([SDK / 'platform-tools/adb', *command], capture_output=True, text=True)
    if done.returncode:
        raise SystemExit(f"adb {' '.join(map(str, command))}\n{done.stdout}{done.stderr}")
    return done.stdout


def label(name):
    """The English text of the app, so that a new wording needs no change here."""
    for path in sorted((ROOT / 'app/src/main/res/values').glob('*.xml')):
        for entry in ElementTree.parse(path).getroot().iter('string'):
            if entry.get('name') == name:
                return entry.text
    raise SystemExit(f'the app has no text {name}')


def center(screen, wanted, checkable=False):
    """The middle of the node that shows the text, or of the first check box."""
    for node in ElementTree.fromstring(screen).iter('node'):
        if node.get('checkable') == 'true' if checkable else node.get('text') == wanted:
            left, top, right, bottom = map(int, re.findall(r'\d+', node.get('bounds')))
            return (left + right) // 2, (top + bottom) // 2
    return None


def crash(log):
    """The lines of the first crash of the app in the log, or nothing."""
    lines = log.splitlines()
    for number, line in enumerate(lines):
        if ('FATAL EXCEPTION' in line and any(f'Process: {PACKAGE},' in later for later in lines[number:number + 3])) or f'ANR in {PACKAGE}' in line:
            return '\n'.join(lines[number:number + 30])
    return None


def find(wanted, checkable=False, seconds=90):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        failure = crash(adb('logcat', '-d', '-b', 'main,system,crash'))
        if failure:
            raise SystemExit(f'the release build crashed\n{failure}')
        # The dump fails while the screen still moves; the next round reads it again.
        dumped = subprocess.run([SDK / 'platform-tools/adb', 'exec-out', 'uiautomator', 'dump', '/dev/tty'], capture_output=True, text=True).stdout
        screen = dumped[dumped.find('<?xml'):dumped.rfind('>') + 1]
        point = center(screen, wanted, checkable) if screen else None
        if point:
            return point
        time.sleep(1)
    raise SystemExit(f'the release build did not show "{wanted}" in {seconds} seconds')


def tap(point):
    adb('shell', 'input', 'tap', *map(str, point))


def signed(apk, folder):
    tools = max((SDK / 'build-tools').iterdir(), key=lambda p: [int(n) for n in re.findall(r'\d+', p.name)])
    key, result = Path(folder) / 'run.p12', Path(folder) / 'app.apk'
    subprocess.run(['keytool', '-genkeypair', '-keystore', key, '-storetype', 'PKCS12', '-storepass', 'one-run', '-alias', 'run',
                    '-keyalg', 'RSA', '-keysize', '2048', '-validity', '1', '-dname', 'CN=one run'], check=True, capture_output=True)
    subprocess.run([tools / 'apksigner', 'sign', '--ks', key, '--ks-pass', 'pass:one-run', '--out', result, apk], check=True)
    return result


def main(apk):
    if f'package:{PACKAGE}' in adb('shell', 'pm', 'list', 'packages', PACKAGE).split():
        raise SystemExit(f'{PACKAGE} is installed on this phone already')
    with tempfile.TemporaryDirectory() as folder:
        adb('install', signed(apk, folder))
    try:
        adb('logcat', '-c')
        started = time.monotonic()
        adb('shell', 'am', 'start', '-W', '-n', f'{PACKAGE}/.MainActivity')
        find(label('terms_gate_accept'))
        print(f'the terms are on the screen after {time.monotonic() - started:.1f}s')
        tap(find('the check box of the terms', checkable=True))
        tap(find(label('terms_gate_accept')))
        find(label('onboarding_take_tour'))
        print(f'the introduction is on the screen after {time.monotonic() - started:.1f}s')
    finally:
        adb('uninstall', PACKAGE)


if __name__ == '__main__':
    if len(sys.argv) != 2 or not SDK.is_absolute():
        sys.exit(__doc__ + '\nANDROID_HOME must name the Android SDK.')
    main(sys.argv[1])
