"""The gate on small repositories (B-BR-PARITY-04): every kind of Android change and what it answers."""
import contextlib
import io
import json
import subprocess
import tempfile
import unittest
from pathlib import Path

import cli
from texts import node, renewed, unequal, value

HOME = "app/src/main/kotlin/com/anpfuel/app/ui/home/HomeScreen.kt"
SWIFT = "iosApp/Sources/AnpFuelShell/HomeView.swift"
KOTLIN = '''package com.anpfuel.app.ui.home
@Composable
fun HomeScreen(onOpen: () -> Unit) {
    if (days <= 7) Text(stringResource(R.string.home_title), Modifier.padding(16.dp))
    Button(onClick = onOpen) { Text(stringResource(R.string.home_open)) }
}
class Host { fun start() { HomeScreen {} } }
'''
VIEW = '''struct HomeView: View {
    var body: some View {
        Text(String(localized: "android.home_title")).padding(16)
        Button(String(localized: "android.home_open")) { open() }
    }
}
'''
TEXTS = {"home_title": ("Prices", "Preços"), "home_open": ("Open", "Abrir")}


def resources(texts, language):
    rows = "".join(f'    <string name="{k}">{v[language]}</string>\n' for k, v in texts.items())
    return f"<resources>\n{rows}</resources>\n"


def catalog(texts):
    def unit(value):
        return {"stringUnit": {"state": "translated", "value": value}}
    return json.dumps({"sourceLanguage": "en", "strings": {
        f"android.{k}": {"localizations": {"en": unit(v[0]), "pt-BR": unit(v[1])}} for k, v in texts.items()}}, ensure_ascii=False)


class Repository(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.git("init", "-q", "-b", "main")
        self.write(HOME, KOTLIN)
        self.write(SWIFT, VIEW)
        self.texts(TEXTS)
        self.write("app/src/test/kotlin/HomeTest.kt", "class HomeTest\n")
        self.write("app/build.gradle.kts", "version = 1\n")
        self.write(cli.REGISTER, json.dumps({
            "languages": {"en": "values", "pt-BR": "values-pt-rBR"},
            "units": {"home": {"android": ["app/src/main/kotlin/com/anpfuel/app/ui/home/**"], "screens": ["Home"],
                               "ios": ["AnpFuelShell/HomeView"]}},
            "items": []}))
        self.assertEqual(0, self.run_tool("order", "--write")[0])
        self.commit("start")
        self.git("checkout", "-q", "-b", "work")

    def git(self, *arguments):
        return subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", *arguments],
                              cwd=self.root, check=True, capture_output=True, text=True).stdout.strip()

    def commit(self, message):
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message)

    def write(self, path, text):
        file = self.root / path
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(text, encoding="utf-8")

    def texts(self, texts, ios=None):
        for language, folder in enumerate(("values", "values-pt-rBR")):
            self.write(f"app/src/main/res/{folder}/strings.xml", resources(texts, language))
        self.write("iosApp/Sources/AnpFuelShell/Localizable.xcstrings", catalog(texts if ios is None else ios))

    def run_tool(self, *arguments):
        out = io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
            code = cli.main(["--root", str(self.root), *arguments])
        return code, out.getvalue()

    def passes(self, *arguments):
        code, out = self.run_tool("check", "--base", "main", *arguments)
        self.assertEqual(0, code, out)
        return out

    def fails(self, *words):
        code, out = self.run_tool("check", "--base", "main")
        self.assertEqual(1, code, out)
        for word in words:
            self.assertIn(word, out)
        return out

    def register(self):
        return json.loads((self.root / cli.REGISTER).read_text())


class Gate(Repository):
    def test_nothing_changed(self):
        self.assertIn("nothing of the two apps", self.passes())
        self.write("backend/main.go", "package main\n")
        self.assertIn("nothing of the two apps", self.passes())
        self.assertIn("1 equivalent", self.passes("--full"))

    def test_android_changed_alone_fails_and_says_what_to_do(self):
        self.write(HOME, KOTLIN.replace("<= 7", "<= 14"))
        self.fails("home", "- value 7", "+ value 14", "HomeView.swift", "ios_parity record home")

    def test_ios_adjusted_in_the_same_change(self):
        self.write(HOME, KOTLIN.replace("16.dp", "24.dp"))
        self.write(SWIFT, VIEW.replace("16", "24"))
        self.assertIn("home: iOS changed too", self.passes())

    def test_an_ios_comment_is_no_adjustment(self):
        self.write(HOME, KOTLIN.replace("16.dp", "24.dp"))
        self.write(SWIFT, "// 24\n" + VIEW)
        self.fails("home")

    def test_recorded_as_pending(self):
        self.write(HOME, KOTLIN.replace("<= 7", "<= 14"))
        code, out = self.run_tool("record", "home", "--base", "main", "--pending", "Prices up to 14 days old", "--risk", "high")
        self.assertEqual(0, code, out)
        self.passes()
        item = self.register()["items"][0]
        self.assertEqual(("home", "pending", "high"), (item["unit"], item["state"], item["risk"]))
        self.assertIn("Prices up to 14 days old", self.run_tool("pending")[1])

    def test_a_record_covers_only_the_change_it_saw(self):
        self.write(HOME, KOTLIN.replace("<= 7", "<= 14"))
        self.run_tool("record", "home", "--base", "main", "--equivalent", "iOS already used 14")
        self.passes()
        self.write(HOME, KOTLIN.replace("<= 7", "<= 21"))
        self.fails("+ value 21")

    def test_a_record_survives_other_work_that_reaches_main(self):
        self.write(HOME, KOTLIN.replace("<= 7", "<= 14"))
        self.run_tool("record", "home", "--base", "main", "--not-ios", "Only Android keeps this cache")
        self.commit("work")
        self.git("checkout", "-q", "main")
        self.write(HOME.replace("HomeScreen", "HomeFooter"), "fun footer() = 33\n")
        self.commit("other")
        self.git("checkout", "-q", "work")
        self.git("merge", "-q", "--no-edit", "main")
        self.passes()

    def test_a_record_that_main_already_has_goes_away(self):
        self.write(HOME, KOTLIN.replace("<= 7", "<= 14"))
        self.run_tool("record", "home", "--base", "main", "--not-ios", "Only Android keeps this cache")
        register = self.register()
        register["units"]["parts"] = {"android": ["app/src/main/kotlin/com/anpfuel/app/ui/components/**"], "ios": ["AnpFuelShell/HomeView"]}
        self.write(cli.REGISTER, json.dumps(register))
        self.write("app/src/main/kotlin/com/anpfuel/app/ui/components/Part.kt", "val a = 3\n")
        self.commit("work")
        self.git("branch", "-f", "main")
        self.write("app/src/main/kotlin/com/anpfuel/app/ui/components/Part.kt", "val a = 4\n")
        self.run_tool("record", "parts", "--base", "main", "--equivalent", "iOS has 4")
        self.assertNotIn("reviewed", self.register()["units"]["home"])
        self.assertIn("reviewed", self.register()["units"]["parts"])

    def test_a_reason_is_required(self):
        self.write(HOME, KOTLIN.replace("<= 7", "<= 14"))
        code, out = self.run_tool("record", "home", "--base", "main", "--not-ios", " ")
        self.assertEqual(1, code)
        self.assertIn("reason", out)

    def test_nothing_to_record_is_an_error(self):
        code, out = self.run_tool("record", "home", "--base", "main", "--equivalent", "no change")
        self.assertEqual(1, code)
        self.assertIn("did not change", out)

    def test_refactoring_tests_and_build_files_pass(self):
        self.write(HOME, KOTLIN.replace("onOpen", "onOpenCity").replace("class Host", "// host\nclass Host"))
        self.write("app/src/test/kotlin/HomeTest.kt", "class HomeTest { val x = 99 }\n")
        self.write("app/build.gradle.kts", "version = 2\n")
        self.passes()

    def test_a_renamed_file_passes(self):
        self.git("mv", HOME, HOME.replace("HomeScreen.kt", "ExploreParts.kt"))
        self.write(HOME, KOTLIN.split("@Composable")[0])
        self.passes()

    def test_code_moved_between_units_passes(self):
        register = self.register()
        register["units"]["parts"] = {"android": ["app/src/main/kotlin/com/anpfuel/app/ui/components/**"], "ios": ["AnpFuelShell/HomeView"]}
        self.write(cli.REGISTER, json.dumps(register))
        self.commit("parts")
        self.git("branch", "-f", "main")
        button = "    Button(onClick = onOpen) { Text(stringResource(R.string.home_open)) }\n"
        self.write(HOME, KOTLIN.replace(button, "    OpenButton(onOpen)\n"))
        self.write("app/src/main/kotlin/com/anpfuel/app/ui/components/OpenButton.kt",
                   "@Composable\nfun OpenButton(onOpen: () -> Unit) {\n" + button + "}\n")
        self.passes()

    def test_an_android_only_unit_never_asks(self):
        register = self.register()
        register["units"]["wiring"] = {"android": ["data/src/main/kotlin/com/anpfuel/data/di/**"], "android_only": "Dependency injection"}
        self.write(cli.REGISTER, json.dumps(register))
        self.write("data/src/main/kotlin/com/anpfuel/data/di/HomeModule.kt", "val timeout = 30\n")
        self.passes()

    def test_a_unit_that_is_missing_as_a_whole_stays_covered(self):
        register = self.register()
        coins = "app/src/main/kotlin/com/anpfuel/app/ui/coins/CoinsScreen.kt"
        register["units"]["coins"] = {"android": [str(Path(coins).parent) + "/**"], "screens": ["Coins"], "ios": []}
        register["items"].append({"unit": "coins", "state": "pending", "what": "The whole page", "risk": "low", "since": "abc"})
        self.write(cli.REGISTER, json.dumps(register))
        self.write(coins, "@Composable\nfun CoinsScreen() { Spacer(5.dp) }\n")
        self.passes()

    def test_a_unit_without_an_ios_part_on_purpose_never_asks(self):
        register = self.register()
        register["units"]["push"] = {"android": ["app/src/main/kotlin/com/anpfuel/app/push/**"]}
        self.write(cli.REGISTER, json.dumps(register))
        self.write("app/src/main/kotlin/com/anpfuel/app/push/Push.kt", "fun wait() = 5\n")
        self.fails("The unit push names no iOS file and has no item that says why")
        register["items"] = [{"unit": "push", "state": "different", "what": "No push", "why": "Needs a server part"}]
        self.write(cli.REGISTER, json.dumps(register))
        self.commit("push")
        self.git("branch", "-f", "main")
        self.write("app/src/main/kotlin/com/anpfuel/app/push/Push.kt", "fun wait() = 6\n")
        self.passes()

    def test_missing_base_fails(self):
        code, out = self.run_tool("check", "--base", "nowhere")
        self.assertEqual(1, code)
        self.assertIn("nowhere", out)


class Screens(Repository):
    def test_a_new_screen_needs_an_entry(self):
        self.write("app/src/main/kotlin/com/anpfuel/app/ui/trip/TripScreen.kt", "@Composable\nfun TripScreen() {}\n")
        self.fails("TripScreen.kt", "no unit")

    def test_a_new_screen_in_a_known_folder_needs_an_entry(self):
        self.write(HOME.replace("HomeScreen", "DetailScreen"), "@Composable\nfun DetailScreen() {}\n")
        self.fails("Detail", "screens")

    def test_a_removed_screen_must_leave_the_register(self):
        (self.root / HOME).unlink()
        self.write(HOME.replace("HomeScreen", "Other"), KOTLIN)
        self.fails("Home", "no longer exists")

    def test_a_missing_ios_file(self):
        (self.root / SWIFT).unlink()
        self.write(SWIFT.replace("HomeView", "Other"), VIEW)
        self.fails("AnpFuelShell/HomeView")


class Texts(Repository):
    def test_a_new_android_text_must_reach_ios_or_the_register(self):
        texts = TEXTS | {"home_new": ("New", "Novo")}
        self.texts(texts, ios=TEXTS)
        self.write(HOME, KOTLIN.replace("R.string.home_title", "R.string.home_title, R.string.home_new"))
        self.fails("home_new", "Novo")
        code, out = self.run_tool("record", "home", "--base", "main", "--pending", "New line on the page", "--risk", "low")
        self.assertEqual(0, code, out)
        self.assertEqual(["home_new"], self.register()["items"][0]["texts"])
        self.passes()

    def test_a_recorded_text_that_reached_ios_must_leave_the_register(self):
        register = self.register()
        register["items"].append({"unit": "home", "state": "pending", "what": "x", "risk": "low", "since": "abc", "texts": ["home_title"]})
        self.write(cli.REGISTER, json.dumps(register))
        self.fails("home_title", "iOS has it now")

    def test_a_changed_translation_is_found_and_copied(self):
        texts = TEXTS | {"home_title": ("Prices", "Preços hoje")}
        self.texts(texts, ios=TEXTS)
        self.fails("home_title", "pt-BR", "texts --write")
        self.assertEqual(0, self.run_tool("texts", "--write")[0])
        self.passes()

    def test_a_text_that_android_dropped(self):
        self.texts({"home_open": TEXTS["home_open"]}, ios=TEXTS)
        self.write(HOME, KOTLIN.replace("R.string.home_title", "R.string.home_open"))
        self.fails("android.home_title", "Android")

    def test_a_text_that_only_dead_code_uses_is_ignored(self):
        self.texts(TEXTS | {"home_old": ("Old", "Velho")}, ios=TEXTS)
        self.write(HOME, KOTLIN + "@Composable\nprivate fun Unused() { Text(stringResource(R.string.home_old)) }\n")
        self.assertNotIn("home_old", self.run_tool("check", "--base", "main")[1].split("Android changed")[0])

    def test_the_same_words_under_an_ios_key_count(self):
        ios = json.loads(catalog(TEXTS))
        ios["strings"]["home.open"] = ios["strings"].pop("android.home_open")
        self.texts(TEXTS)
        self.write("iosApp/Sources/AnpFuelShell/Localizable.xcstrings", json.dumps(ios))
        self.write(SWIFT, VIEW.replace("android.home_open", "home.open"))
        self.passes()

    def test_a_number_that_swift_already_formatted_is_the_same_text(self):
        self.texts({**TEXTS, "home_open": ("%1$d stations", "%1$d postos")}, {**TEXTS, "home_open": ("%1$@ stations", "%1$@ postos")})
        self.commit("text")
        self.git("branch", "-f", "main")
        self.passes()
        self.texts({**TEXTS, "home_open": ("%1$d stations", "%1$d postos")}, {**TEXTS, "home_open": ("%2$@ stations", "%2$@ postos")})
        self.fails("home_open")

    def test_a_number_with_separators_is_the_same_text_and_swift_gets_a_format_that_it_knows(self):
        self.texts({**TEXTS, "home_open": ("%,d stations of %2$,d", "%,d postos de %2$,d")},
                   {**TEXTS, "home_open": ("%lld stations of %2$lld", "%lld postos de %2$lld")})
        self.passes()
        self.texts({**TEXTS, "home_open": ("%,d places", "%,d lugares")}, {**TEXTS, "home_open": ("%lld stations", "%lld postos")})
        self.fails("home_open")
        self.run_tool("texts", "--write")
        found = json.loads((self.root / "iosApp/Sources/AnpFuelShell/Localizable.xcstrings").read_text())["strings"]
        self.assertEqual("%lld lugares", found["android.home_open"]["localizations"]["pt-BR"]["stringUnit"]["value"])
        self.passes()

    def test_ios_may_say_zero_with_the_words_that_android_uses_for_many(self):
        # Portuguese counts zero as one, so Android asks for "other" in code and iOS needs the form "zero".
        android = {"one": "%lld moeda", "other": "%lld moedas"}
        self.assertEqual({}, unequal({"coins": {"pt-BR": android}}, {"android.coins": {"pt-BR": {"zero": "%lld moedas", **android}}}))
        self.assertEqual({"coins": ["pt-BR"]}, unequal({"coins": {"pt-BR": android}}, {"android.coins": {"pt-BR": {"zero": "nada", **android}}}))
        self.assertEqual({"coins": ["pt-BR"]}, unequal({"coins": {"pt-BR": android}}, {"android.coins": {"pt-BR": {"zero": "%lld moedas"}}}))
        before = node({"zero": "%lld moedas", "one": "%lld moeda", "other": "%lld moedas"})
        self.assertEqual({"zero": "%lld pontos", "one": "%lld ponto", "other": "%lld pontos"},
                         value(node(renewed(before, {"one": "%lld ponto", "other": "%lld pontos"}))))
        self.assertEqual("%lld pontos", renewed(before, "%lld pontos"))
        self.assertEqual(android, renewed(None, android))

    def test_a_plural_without_its_number_says_what_it_counts(self):
        forms = {"one": "ponto", "other": "pontos"}
        written = node(forms)
        self.assertEqual("%#@count@", written["stringUnit"]["value"])
        self.assertEqual({"count": {"argNum": 1, "formatSpecifier": "lld", "variations": {"plural": {
            quantity: node(text) for quantity, text in forms.items()}}}}, written["substitutions"])
        self.assertEqual(forms, value(written))
        self.assertNotIn("substitutions", node({"one": "%lld ponto", "other": "%lld pontos"}))
        self.assertNotIn("substitutions", node({"one": "um ponto", "other": "%lld pontos"}))

    def test_a_text_that_swift_starts_to_use_is_copied_in_every_language(self):
        self.texts(TEXTS | {"home_new": ("%1$d new", "%1$d novos")}, ios=TEXTS)
        self.write(HOME, KOTLIN.replace("R.string.home_open", "R.string.home_new"))
        self.write(SWIFT, VIEW.replace("android.home_open", "android.home_new"))
        code, out = self.run_tool("texts")
        self.assertEqual(1, code)
        self.assertIn("android.home_new", out)
        self.run_tool("texts", "--write")
        found = json.loads((self.root / "iosApp/Sources/AnpFuelShell/Localizable.xcstrings").read_text())["strings"]
        self.assertEqual("%1$lld novos", found["android.home_new"]["localizations"]["pt-BR"]["stringUnit"]["value"])
        self.assertEqual(["android.home_new", "android.home_open", "android.home_title"], sorted(found))
        self.assertEqual(0, self.run_tool("texts")[0])


class Order(Repository):
    """The parts of a screen stand in the same order, with the same means and design values (B-BR-PARITY-07 and 08)."""

    def test_a_section_that_moved_on_one_side_only(self):
        parts = VIEW.splitlines(keepends=True)
        self.write(SWIFT, "".join(parts[:2] + [parts[3], parts[2]] + parts[4:]))
        self.fails("Home", "home_title", "home_open", "order")
        parts = KOTLIN.splitlines(keepends=True)
        self.write(HOME, "".join(parts[:3] + [parts[4], parts[3]] + parts[5:]))
        self.passes()

    def test_a_section_that_stays_elsewhere_on_ios(self):
        parts = KOTLIN.splitlines(keepends=True)
        self.write(HOME, "".join(parts[:3] + [parts[4], parts[3]] + parts[5:]))
        self.run_tool("record", "home", "--base", "main", "--different", "The button comes last", "--why", "The thumb reaches it")
        self.fails("The order of the screen Home differs")
        self.run_tool("order", "--write")
        self.passes()

    def test_a_screen_without_an_order(self):
        self.write(cli.ORDER, "{}\n")
        self.fails("Home", "order --write")

    def test_a_means_that_ios_lacks(self):
        self.write(HOME, KOTLIN.replace("    Button(", "    if (busy) CircularProgressIndicator()\n    Button("))
        self.write(SWIFT, VIEW.replace("16", "17"))
        self.fails("Home", "loading")
        register = self.register()
        register["items"].append({"unit": "home", "state": "different", "what": "No wait", "why": "It is instant", "kinds": ["loading"]})
        self.write(cli.REGISTER, json.dumps(register))
        self.passes()

    def test_a_design_value_that_differs(self):
        colors = "app/src/main/kotlin/com/anpfuel/app/ui/home/Look.kt"
        self.write(colors, "val Mist = Color(0xFFF3F3F0)\n")
        self.write(SWIFT, VIEW + "let mist = Color(hex: 0xF3F3F0)\n")
        self.write(cli.REGISTER, json.dumps(self.register() | {"look": {"home/Look Mist": "AnpFuelShell/HomeView mist"}}))
        self.passes()
        self.write(colors, "val Mist = Color(0xFFFFFFFF)\n")
        self.fails("Mist", "#FFFFFF", "#F3F3F0")
        self.write(colors, "val Fog = Color(0xFFFFFFFF)\n")
        self.fails("home/Look Mist", "nothing")
        self.git("add", "-A")
        self.git("mv", colors, colors.replace("Look.kt", "Tones.kt"))
        self.fails("home/Look.kt does not exist", "Write its new name into `look`")


class Fixtures(Repository):
    """The examples of contracts/testdata prove a rule on both sides (B-BR-PARITY-06)."""

    def setUp(self):
        super().setUp()
        self.write("contracts/testdata/parity/savings-v1.psv", "saving | 1 | 2\n")
        self.write("app/src/test/kotlin/HomeTest.kt", 'class HomeTest { val file = "parity/savings-v1.psv" }\n')

    def test_an_example_that_only_android_reads(self):
        self.fails("parity/savings-v1.psv", "no iOS test")
        self.write("iosApp/Tests/AnpFuelCoreTests/HomeTests.swift", 'let file = "savings-v1"\n')
        self.passes()

    def test_a_word_in_the_code_is_no_example(self):
        self.write("contracts/testdata/i18n/routes.json", "{}\n")
        self.write("app/src/test/kotlin/HomeTest.kt", 'class HomeTest { val file = "savings-v1"; val routes = json("routes") }\n')
        self.assertNotIn("routes.json", self.run_tool("check", "--base", "main")[1])

    def test_an_item_may_name_it_until_ios_reads_it(self):
        register = self.register()
        register["items"].append({"unit": "home", "state": "pending", "what": "Savings", "risk": "low", "since": "abc",
                                  "fixtures": ["parity/sav*"]})
        self.write(cli.REGISTER, json.dumps(register))
        self.passes()
        self.write("iosApp/Tests/AnpFuelCoreTests/HomeTests.swift", 'let file = "savings-v1"\n')
        self.fails("parity/sav*", "Savings", "Take it out")

    def test_the_register_may_say_why_only_android_proves_it(self):
        register = self.register() | {"only_android_examples": {"Only the server uses it": ["parity/sav*"]}}
        self.write(cli.REGISTER, json.dumps(register))
        self.passes()
        self.write("iosApp/Tests/AnpFuelCoreTests/HomeTests.swift", 'let file = "savings-v1"\n')
        self.fails("parity/sav*", "Take it out")

    def test_a_shared_rule_that_android_does_not_read(self):
        self.write("app/src/test/kotlin/HomeTest.kt", "class HomeTest\n")
        self.write("iosApp/Tests/AnpFuelCoreTests/HomeTests.swift", 'let file = "savings-v1"\n')
        self.fails("parity/savings-v1.psv", "no Android test")


if __name__ == "__main__":
    unittest.main()
