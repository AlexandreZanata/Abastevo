"""The map library that ships is the one that the project owner authorized in the source register."""
import hashlib
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[2]
REGISTER = ROOT / 'docs/architecture/sources/register.md'
LIBRARY = ROOT / 'maps/engine/vendor/sdk-release.aar'
DECISION = re.compile(r'On (\d{4}-\d{2}-\d{2}) the \w+ project owner authorized ')


def authorized(register):
    """The SHA-256 in the newest decision. A hash named elsewhere in the register authorizes nothing."""
    decisions = {}
    for section in re.findall(r'(?ms)^## CoMaps engine decision\n(.*?)(?=^## |\Z)', register):
        for paragraph in section.split('\n\n'):
            text = ' '.join(paragraph.split())
            if decision := DECISION.match(text):
                decisions.setdefault(decision[1], []).append(re.findall(r'\bAAR SHA-256 `([0-9a-f]{64})`', text))
    newest = decisions[max(decisions)] if decisions else []
    if len(newest) != 1 or len(newest[0]) != 1:
        raise ValueError('expected one newest decision that names one AAR SHA-256')
    return newest[0][0]


class EngineDecisionTest(unittest.TestCase):
    FIRST, SECOND = 'a' * 64, 'b' * 64
    SECTION = '## CoMaps engine decision\n\n'

    def decision(self, day, digest):
        return (f'On {day} the Someone project owner authorized use of the CoMaps\nengine. This decision covers\n'
                f'the revision for two ABIs, AAR SHA-256\n`{digest}`.\n')

    def test_the_shipped_library_is_the_authorized_one(self):
        shipped = hashlib.sha256(LIBRARY.read_bytes()).hexdigest()
        self.assertEqual(shipped, authorized(REGISTER.read_text(encoding='utf-8')),
                         'maps/engine/vendor/sdk-release.aar is not the library in the decision of the project owner in '
                         'docs/architecture/sources/register.md. Ask the owner and record the answer there.')

    def test_only_the_newest_decision_authorizes_a_library(self):
        text = self.SECTION + self.decision('2026-12-26', self.FIRST)
        self.assertEqual(authorized(text), self.FIRST)
        mention = f'\nThe new AAR SHA-256 is\n`{self.SECOND}`. Reopen the distribution review for this change.\n'
        self.assertEqual(authorized(text + mention), self.FIRST)
        later = self.decision('2026-12-28', self.SECOND)
        self.assertEqual(authorized(text + '\n' + later), self.SECOND)
        self.assertEqual(authorized(text + '\n## Another source\n\n' + later), self.FIRST)

    def test_a_missing_or_ambiguous_decision_authorizes_nothing(self):
        text = self.SECTION + self.decision('2026-12-26', self.FIRST)
        for register in ('', text.replace('authorized', 'considered'), text.replace(self.FIRST, 'a' * 63),
                         text + '\n' + self.decision('2026-12-26', self.SECOND),
                         text + '\n' + self.decision('2026-12-28', 'pending'),
                         text.replace('.\n', f'.\nAAR SHA-256 `{self.SECOND}`.\n')):
            with self.subTest(register=register), self.assertRaises(ValueError):
                authorized(register)


if __name__ == '__main__':
    unittest.main()
