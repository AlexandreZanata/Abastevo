#!/usr/bin/env python3
"""Run the chosen device tests of the app on the connected virtual phone, one process per class.

    ./gradlew :app:assembleDebug :app:assembleDebugAndroidTest
    python3 scripts/android/device_run.py          every chosen class
    python3 scripts/android/device_run.py 2/3      the second of three parts of about the same duration

`connectedDebugAndroidTest` starts the app again for every test, and that start takes longer than most tests. Here each
class gets a new process and cleared data, and its tests share them. The classes of OWN_PROCESS keep a new process and
cleared data for every test. A test is never repeated: a failure, a skipped test and a test that did not run end the run
with an error.
"""
from pathlib import Path
import os
import re
import shutil
import subprocess
import sys
import time
import xml.etree.ElementTree as ElementTree

import device_tests

APK = device_tests.ROOT / 'app/build/outputs/apk'
APKS = (APK / 'debug/app-debug.apk', APK / 'androidTest/debug/app-debug-androidTest.apk')
RESULTS = device_tests.ROOT / 'app/build/outputs/androidTest-results/connected'
PACKAGE = 'com.anpfuel.app.debug'
RUNNER = f'{PACKAGE}.test/androidx.test.runner.AndroidJUnitRunner'
# Seconds. A process that did not end by then hangs: the slowest class needs two minutes on a machine of GitHub.
CLASS_LIMIT, TEST_LIMIT = 600, 180

# They start the whole app or judge what is left after its process died, so each test needs a phone that never ran it.
OWN_PROCESS = {
    *device_tests.APP_JOURNEYS,
    'com.anpfuel.app.validation.AppendixA2PostSyncTest',
}

# Measured on the machines of GitHub, only to divide the classes evenly: seconds for a class, for each of its tests, and
# for a test with its own process.
START, TEST, OWN_TEST = 3, 2, 8


def adb(*command, check=True, timeout=120):
    tool = Path(os.environ['ANDROID_HOME'], 'platform-tools/adb')
    done = subprocess.run([tool, *map(str, command)], capture_output=True, timeout=timeout)
    text = done.stdout.decode(errors='replace').replace('\r', '')
    if check and done.returncode:
        raise SystemExit(f"adb {' '.join(map(str, command))}\n{text}{done.stderr.decode(errors='replace')}")
    return text


def cost(name, tests):
    return tests * OWN_TEST if name in OWN_PROCESS else START + tests * TEST


def share(part, parts, counts):
    """The classes of one part. Every class is in exactly one part, and the longest ones are spread first."""
    if not 1 <= part <= parts:
        raise SystemExit(f'there is no part {part} of {parts}')
    loads, chosen = [0] * parts, [[] for _ in range(parts)]
    for name in sorted(counts, key=lambda n: (-cost(n, counts[n]), n)):
        lightest = loads.index(min(loads))
        loads[lightest] += cost(name, counts[name])
        chosen[lightest].append(name)
    return chosen[part - 1]


def counts(root=device_tests.ROOT):
    """How many tests each chosen class of the app has, from its source."""
    found = {}
    for path in (root / 'app/src/androidTest').rglob('*.kt'):
        source = path.read_text(encoding='utf-8')
        package = re.search(r'(?m)^package ([\w.]+)', source)
        name = f'{package.group(1)}.{path.stem}' if package else path.stem
        if name in device_tests.APP:
            found[name] = len(re.findall(r'@(?:org\.junit\.)?Test\b', source))
    return found


def results(output):
    """The tests that one instrumentation announced, as (class, method, state, trace), and what stopped it or None."""
    cases, status, announced, key, summary = [], {}, 0, None, None
    stopped = 'the instrumentation gave no result'
    for line in output.splitlines():
        if match := re.match(r'INSTRUMENTATION_STATUS: (\w+)=(.*)', line):
            key = match.group(1)
            status[key] = match.group(2)
        elif match := re.match(r'INSTRUMENTATION_STATUS_CODE: (-?\d+)', line):
            code = int(match.group(1))
            announced = max(announced, int(status.get('numtests', 0)))
            test = (status.get('class', ''), status.get('test', ''))
            if code == 1:
                cases.append([*test, 'error', 'the process ended during this test'])
            else:
                state = {0: 'passed', -3: 'skipped', -4: 'skipped', -2: 'failure'}.get(code, 'error')
                if cases and cases[-1][:2] == list(test):
                    cases.pop()
                cases.append([*test, state, status.get('stack', '')])
            status, key = {}, None
        elif match := re.match(r'INSTRUMENTATION_(RESULT|FAILED|ABORTED|CODE): ?(.*)', line):
            key = None
            if match.group(1) == 'RESULT' and match.group(2).startswith('stream='):
                summary = []
            if match.group(1) == 'CODE':
                stopped = None if match.group(2) == '-1' and stopped == 'the instrumentation gave no result' else stopped
            elif match.group(1) != 'RESULT' or 'Msg=' in line:
                stopped = match.group(2)
        elif key:
            status[key] += '\n' + line
        elif summary is not None:
            summary.append(line)
    if stopped is None and len(cases) != announced:
        stopped = f'{len(cases)} of {announced} tests ran'
    if stopped is None and not cases:
        stopped = 'it has no test'
    # A failure after the last test, such as in the end of the class, appears only in the summary.
    text = '\n'.join(summary or []).strip()
    if stopped is None and all(case[2] in ('passed', 'skipped') for case in cases) and not re.search(r'(?m)^OK \(\d+ tests?\)', text):
        stopped = f'the summary names no success: {text}'
    return [tuple(case) for case in cases], stopped


def printable(text):
    """XML has no place for the control characters that a trace may hold."""
    return re.sub(r'[^\t\n\x20-\ud7ff\ue000-\ufffd]', '?', text)


def report(name, cases, stopped, seconds):
    suite = ElementTree.Element('testsuite', name=name, tests=str(len(cases)), time=f'{seconds:.1f}')
    for cls, method, state, trace in cases:
        case = ElementTree.SubElement(suite, 'testcase', classname=cls, name=method)
        if state != 'passed':
            ElementTree.SubElement(case, state).text = printable(trace)
    if stopped:
        case = ElementTree.SubElement(suite, 'testcase', classname=name, name='(the whole class)')
        ElementTree.SubElement(case, 'error').text = printable(stopped)
    return suite


def instrument(target, *options, limit=CLASS_LIMIT):
    adb('shell', 'pm', 'clear', PACKAGE)
    try:
        return adb('shell', 'am', 'instrument', '-r', '-w', *options, '-e', 'class', target, RUNNER, check=False, timeout=limit)
    except subprocess.TimeoutExpired as slow:
        adb('shell', 'am', 'force-stop', PACKAGE)
        output = (slow.stdout or b'').decode(errors='replace').replace('\r', '')
        return f'{output}\nINSTRUMENTATION_ABORTED: no result after {limit} s\n'


def run_class(name):
    if name not in OWN_PROCESS:
        return results(instrument(name))
    listed, stopped = results(instrument(name, '-e', 'log', 'true', limit=TEST_LIMIT))
    if stopped:
        return [], stopped
    cases, problems = [], []
    for _, method, _, _ in listed:
        found, stopped = results(instrument(f'{name}#{method}', limit=TEST_LIMIT))
        cases += found
        problems += [f'{method}: {stopped}'] if stopped else []
        # The next one may hang, and the line of the class comes only after all of them.
        print(f'       {"stopped" if stopped else found[-1][2]}: {name.rpartition(".")[2]}#{method}', flush=True)
    return cases, '; '.join(problems) or None


def main(arguments):
    part, parts = map(int, (arguments or ['1/1'])[0].split('/'))
    chosen = share(part, parts, counts())
    shutil.rmtree(RESULTS, ignore_errors=True)
    RESULTS.mkdir(parents=True)
    for apk in APKS:
        adb('install', '-r', '-t', apk, timeout=300)
    started = time.monotonic()
    for name in chosen:
        adb('logcat', '-c', check=False)
        begun = time.monotonic()
        cases, stopped = run_class(name)
        seconds = time.monotonic() - begun
        bad = [case for case in cases if case[2] != 'passed']
        print(f'{"FAILED" if bad or stopped else "ok":6} {seconds:5.0f} s  {len(cases):3} tests  {name}', flush=True)
        for _, method, state, trace in bad:
            print(f'       {state}: {method}\n         ' + '\n         '.join(trace.splitlines()[:12]))
        if stopped:
            print('       ' + '\n         '.join(stopped.splitlines()[:20]))
        if bad or stopped:
            (RESULTS / f'logcat-{name}.txt').write_text(adb('logcat', '-d', check=False), encoding='utf-8')
        ElementTree.ElementTree(report(name, cases, stopped, seconds)).write(RESULTS / f'TEST-{name}.xml', encoding='utf-8')
    passed, found = device_tests.problems(set(chosen), sorted(RESULTS.glob('TEST-*.xml')))
    print('\n'.join([f'app, part {part} of {parts}: {passed} device tests of {len(chosen)} classes passed in '
                     f'{time.monotonic() - started:.0f} s', *found]))
    return 1 if found else 0


if __name__ == '__main__':
    if len(sys.argv) > 2 or sys.argv[1:] and not re.fullmatch(r'[1-9]\d*/[1-9]\d*', sys.argv[1]):
        sys.exit(__doc__)
    sys.exit(main(sys.argv[1:]))
