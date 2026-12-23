#!/usr/bin/env python3
"""B-BR-LOCALE-01: every in-app language reaches the phone.

The Settings flags switch the app among the languages in
`app/src/main/kotlin/com/anpfuel/app/locale/SupportedLocale.kt` without
touching the system language. Google Play installs an App Bundle as
per-language splits by default, so a phone in English receives only the
English strings: picking another flag then restarts the screen in English.
The app therefore ships every language in its base APK, and each supported
tag must have its own string resources and pass the language filter of the
build, which drops the languages that only libraries translate.

Three checks keep this true:
- `check_source(root)` runs in quick-verify on the source tree;
- `verify_bundle_languages(bundle_config)` runs on the signed AAB before
  upload (see play_bundle.py);
- the instrumented `AppLanguageContractTest` resolves every tag on a device.
"""
from __future__ import annotations

from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[2]
SUPPORTED_LOCALE = Path('app/src/main/kotlin/com/anpfuel/app/locale/SupportedLocale.kt')
APP_BUILD = Path('app/build.gradle.kts')
RESOURCES = Path('app/src/main/res')

# bundletool config.proto: BundleConfig.optimizations = 2,
# Optimizations.splits_config = 1, SplitsConfig.split_dimension = 1,
# SplitDimension.value = 1 (LANGUAGE = 3), SplitDimension.negate = 2.
_OPTIMIZATIONS = 2
_SPLITS_CONFIG = 1
_SPLIT_DIMENSION = 1
_DIMENSION_VALUE = 1
_DIMENSION_NEGATE = 2
_LANGUAGE = 3

_LANGUAGE_BLOCK = re.compile(
    r'\bbundle\s*\{[^{}]*\blanguage\s*\{[^{}]*\benableSplit\s*=\s*false\b[^{}]*\}',
    re.DOTALL,
)

_LANGUAGE_FILTER = re.compile(r'\bresourceConfigurations\s*\+=\s*setOf\(([^)]*)\)')


def supported_tags(source: str) -> list[str]:
    """Tags of the flags offered in Settings, in their declared order."""
    constants = dict(re.findall(r'const val (\w+_TAG)\s*=\s*"([^"]+)"', source))
    listed = re.findall(r'SupportedLocale\(\s*(\w+_TAG)\s*,', source)
    if not listed:
        raise ValueError('no SupportedLocale entries found')
    missing = [name for name in listed if name not in constants]
    if missing:
        raise ValueError(f'unknown locale constants: {", ".join(missing)}')
    return [constants[name] for name in listed]


def resource_dir(tag: str) -> str:
    """Android resource qualifier for a BCP 47 tag; English is the default."""
    language, _, region = tag.partition('-')
    if language == 'en' and not region:
        return 'values'
    return f'values-{language}-r{region}' if region else f'values-{language}'


def bundle_keeps_languages(gradle: str) -> bool:
    return _LANGUAGE_BLOCK.search(gradle) is not None


def kept_languages(gradle: str) -> set[str]:
    """Qualifiers that the build keeps from the app and its libraries; empty without a filter."""
    found = _LANGUAGE_FILTER.search(gradle)
    return set(re.findall(r'"([^"]+)"', found.group(1))) if found else set()


def check_source(root: Path = ROOT) -> list[str]:
    """Return every contract violation in the source tree (empty when it holds)."""
    problems = []
    gradle = (root / APP_BUILD).read_text(encoding='utf-8')
    if not bundle_keeps_languages(gradle):
        problems.append(
            f'{APP_BUILD}: android {{ bundle {{ language {{ enableSplit = false }} }} }} is missing; '
            'Play would install only the device language (B-BR-LOCALE-01)',
        )
    tags = supported_tags((root / SUPPORTED_LOCALE).read_text(encoding='utf-8'))
    kept = kept_languages(gradle)
    for tag in tags:
        qualifier = resource_dir(tag).partition('-')[2] or 'en'
        if qualifier not in kept:
            problems.append(
                f'{tag}: {APP_BUILD} resourceConfigurations lacks "{qualifier}"; '
                'the build would drop this language (B-BR-LOCALE-01)',
            )
        strings = root / RESOURCES / resource_dir(tag) / 'strings.xml'
        if not strings.is_file():
            problems.append(f'{tag}: {strings.relative_to(root)} is missing')
    return problems


def _varint(data: bytes, index: int) -> tuple[int, int]:
    value = shift = 0
    while True:
        if index >= len(data):
            raise ValueError('truncated protobuf varint')
        byte = data[index]
        index += 1
        value |= (byte & 0x7F) << shift
        if not byte & 0x80:
            return value, index
        shift += 7
        if shift > 63:
            raise ValueError('protobuf varint too long')


def _fields(data: bytes):
    """Yield (field number, wire type, value) for one protobuf message."""
    index = 0
    while index < len(data):
        key, index = _varint(data, index)
        number, wire = key >> 3, key & 7
        if wire == 0:
            value, index = _varint(data, index)
        elif wire == 2:
            size, index = _varint(data, index)
            if index + size > len(data):
                raise ValueError('truncated protobuf field')
            value, index = data[index:index + size], index + size
        elif wire == 1:
            value, index = data[index:index + 8], index + 8
        elif wire == 5:
            value, index = data[index:index + 4], index + 4
        else:
            raise ValueError(f'unsupported protobuf wire type {wire}')
        yield number, wire, value


def _messages(data: bytes, number: int) -> list[bytes]:
    return [value for field, wire, value in _fields(data) if field == number and wire == 2]


def language_split_disabled(bundle_config: bytes) -> bool:
    """True when BundleConfig.pb tells Play not to split the bundle by language."""
    for optimizations in _messages(bundle_config, _OPTIMIZATIONS):
        for splits in _messages(optimizations, _SPLITS_CONFIG):
            for dimension in _messages(splits, _SPLIT_DIMENSION):
                values = {field: value for field, wire, value in _fields(dimension) if wire == 0}
                if values.get(_DIMENSION_VALUE) == _LANGUAGE and values.get(_DIMENSION_NEGATE) == 1:
                    return True
    return False


def verify_bundle_languages(bundle_config: bytes) -> None:
    if not language_split_disabled(bundle_config):
        raise ValueError('AAB splits languages: the in-app language picker would fall back to the device language')


def main() -> int:
    problems = check_source()
    for problem in problems:
        print(f'locale contract: {problem}', file=sys.stderr)
    if problems:
        return 1
    print('locale contract: every in-app language ships in the base APK')
    return 0


if __name__ == '__main__':
    sys.exit(main())
