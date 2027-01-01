import copy
import pathlib
import sys
import unittest

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1]))
import forum_agenda  # noqa: E402

PARAGRAPH = "O litro custa R$ 0,19 a mais no mesmo posto, segundo a pesquisa da semana. " * 6
GOOD = {
    "publish_at": "2027-01-15T09:00:00-03:00", "format": "REPORT", "kind": "EDITORIAL", "category": "FUELS",
    "landing_route": "/guias/gnv-compensa/", "title": "A aditivada custa 19 centavos a mais no mesmo posto",
    "excerpt": "A diferença é a mesma há um ano.",
    "body_text": "\n\n".join(part.strip() for part in (
        PARAGRAPH, "Onde muda mais", PARAGRAPH, "- Um item\n- Outro item", "O que muda no tanque", PARAGRAPH,
        "O que fazer agora", PARAGRAPH, "Fontes: ANP, semana de 20 de dezembro de 2026.")),
}


class ForumAgendaTest(unittest.TestCase):
    def faults(self, **changes):
        return forum_agenda.problems({**GOOD, **changes}, {"/guias/gnv-compensa/"})

    def test_takes_a_link_only_to_guides_and_tools_as_the_api_does(self):
        routes = forum_agenda.known_routes()
        self.assertIn("/ferramentas/custo-por-km/", routes)
        self.assertEqual([], [route for route in routes if not route.startswith(("/guias/", "/ferramentas/"))])
        self.assertNotIn("/guias/", routes)

    def test_a_good_post_has_no_problem(self):
        self.assertEqual([], self.faults())

    def test_each_rule_refuses(self):
        body = GOOD["body_text"]
        for expected, changes in {
            "the limit is 80": {"title": "a" * 81},
            "loose spaces": {"title": " " + GOOD["title"]},
            "44 of the title": {"title": "A aditivada custa 44 centavos a mais"},
            "no page /guias/nada/": {"landing_route": "/guias/nada/"},
            "Monday, Wednesday or Friday": {"publish_at": "2027-01-16T09:00:00-03:00"},
            "09:00 of Brasília": {"publish_at": "2027-01-15T09:00:00+00:00"},
            "unknown category": {"category": "GAMES"},
            "exclamation mark": {"excerpt": "A diferença é a mesma!"},
            "empty phrase: descubra": {"excerpt": "Descubra a diferença."},
            "does not name the sources": {"body_text": body.rsplit("\n\n", 1)[0]},
            "a list mixed with text": {"body_text": body.replace("- Um item\n", "Itens:\n")},
            "2 subheadings": {"body_text": body.replace("Onde muda mais\n\n", "")},
            "too short": {"body_text": "Curto.\n\nFontes: ANP."},
        }.items():
            with self.subTest(expected):
                self.assertTrue(any(expected in found for found in self.faults(**changes)), self.faults(**changes))

    def test_missing_field_and_repeated_date(self):
        broken = copy.deepcopy(GOOD)
        del broken["excerpt"]
        self.assertEqual(["missing excerpt"], forum_agenda.problems(broken, set()))
        other = {**GOOD, "title": "Outro título sem número"}
        self.assertEqual({GOOD["publish_at"]: ["repeated date"]}, forum_agenda.validate([GOOD, other]))


if __name__ == "__main__":
    unittest.main()
