from pathlib import Path
import shutil
import tempfile
import unittest

import locale_contract


def _varint(value: int) -> bytes:
    out = bytearray()
    while True:
        byte = value & 0x7F
        value >>= 7
        out.append(byte | (0x80 if value else 0))
        if not value:
            return bytes(out)


def _field(number: int, payload: bytes) -> bytes:
    return _varint(number << 3 | 2) + _varint(len(payload)) + payload


def bundle_config(*, language_split: bool) -> bytes:
    """BundleConfig.pb as AGP writes it: ABI split kept, language split optional."""
    abi = _varint(1 << 3) + _varint(1)
    dimensions = [_field(1, abi)]
    if not language_split:
        dimensions.append(_field(1, _varint(1 << 3) + _varint(3) + _varint(2 << 3) + _varint(1)))
    splits = _field(1, b''.join(dimensions))
    return _field(1, _field(1, b'1.18.1')) + _field(2, splits)


class LocaleContract(unittest.TestCase):
    def test_repository_ships_every_language_in_the_base_apk(self):
        self.assertEqual(locale_contract.check_source(), [])

    def test_supported_tags_follow_the_settings_flags(self):
        source = (locale_contract.ROOT / locale_contract.SUPPORTED_LOCALE).read_text(encoding='utf-8')
        tags = locale_contract.supported_tags(source)
        self.assertEqual(tags[:2], ['pt-BR', 'en'])
        self.assertEqual(len(tags), 8)

    def test_resource_dirs_use_android_qualifiers(self):
        self.assertEqual(locale_contract.resource_dir('en'), 'values')
        self.assertEqual(locale_contract.resource_dir('pt-BR'), 'values-pt-rBR')
        self.assertEqual(locale_contract.resource_dir('zh-CN'), 'values-zh-rCN')
        self.assertEqual(locale_contract.resource_dir('ja'), 'values-ja')

    def test_language_filter_keeps_every_language_of_the_app(self):
        gradle = (locale_contract.ROOT / locale_contract.APP_BUILD).read_text(encoding='utf-8')
        kept = locale_contract.kept_languages(gradle)
        self.assertLessEqual({'en', 'pt-rBR', 'es', 'fr', 'zh-rCN', 'ru', 'de', 'ja'}, kept)
        # A phone that lists Traditional Chinese before English opens in Chinese only while the APK has such a resource.
        self.assertIn('zh-rTW', kept)
        self.assertEqual(locale_contract.kept_languages('android { }'), set())

    def test_language_dropped_by_the_filter_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for relative in (locale_contract.APP_BUILD, locale_contract.SUPPORTED_LOCALE):
                (root / relative).parent.mkdir(parents=True, exist_ok=True)
                shutil.copy(locale_contract.ROOT / relative, root / relative)
            for tag in locale_contract.supported_tags((root / locale_contract.SUPPORTED_LOCALE).read_text()):
                strings = root / locale_contract.RESOURCES / locale_contract.resource_dir(tag) / 'strings.xml'
                strings.parent.mkdir(parents=True, exist_ok=True)
                strings.write_text('<resources/>')
            gradle = root / locale_contract.APP_BUILD
            gradle.write_text(gradle.read_text().replace('"ja", ', '', 1))
            problems = locale_contract.check_source(root)
            self.assertEqual(len(problems), 1)
            self.assertIn('ja: ', problems[0])
            self.assertIn('B-BR-LOCALE-01', problems[0])

    def test_missing_gradle_rule_or_language_resources_fail(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for relative in (locale_contract.APP_BUILD, locale_contract.SUPPORTED_LOCALE):
                (root / relative).parent.mkdir(parents=True, exist_ok=True)
                shutil.copy(locale_contract.ROOT / relative, root / relative)
            for tag in locale_contract.supported_tags((root / locale_contract.SUPPORTED_LOCALE).read_text()):
                strings = root / locale_contract.RESOURCES / locale_contract.resource_dir(tag) / 'strings.xml'
                strings.parent.mkdir(parents=True, exist_ok=True)
                strings.write_text('<resources/>')
            self.assertEqual(locale_contract.check_source(root), [])

            (root / locale_contract.RESOURCES / 'values-ja' / 'strings.xml').unlink()
            gradle = root / locale_contract.APP_BUILD
            gradle.write_text(gradle.read_text().replace('enableSplit = false', 'enableSplit = true'))
            problems = locale_contract.check_source(root)
            self.assertEqual(len(problems), 2)
            self.assertIn('B-BR-LOCALE-01', problems[0])
            self.assertIn('ja', problems[1])

    def test_bundle_config_decides_whether_play_splits_languages(self):
        self.assertTrue(locale_contract.language_split_disabled(bundle_config(language_split=False)))
        self.assertFalse(locale_contract.language_split_disabled(bundle_config(language_split=True)))
        self.assertFalse(locale_contract.language_split_disabled(b''))
        with self.assertRaises(ValueError):
            locale_contract.verify_bundle_languages(bundle_config(language_split=True))
        with self.assertRaises(ValueError):
            locale_contract.language_split_disabled(b'\x12\x05\x0a')


if __name__ == '__main__':
    unittest.main()
