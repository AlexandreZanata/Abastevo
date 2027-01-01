"""What a part of the apps may not reach, read from its sources. A rule that
says "never" is broken by one new line, and no screen shows it. Runs in the
quick verification, without Gradle and without a Mac."""
import json
import pathlib
import re
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
ANDROID = ("app", "application", "data", "domain", "maps/engine")


def code(path):
    """The source without its comments."""
    text = re.sub(r"/\*.*?\*/", "", path.read_text(encoding="utf-8"), flags=re.S)
    return re.sub(r"(?m)(?<!:)//.*$", "", text)


def sources(*folders, suffix=".kt"):
    found = {str(path.relative_to(ROOT)): code(path) for folder in folders for path in sorted((ROOT / folder).rglob("*" + suffix))}
    if not found:
        raise AssertionError(f"no {suffix} file in {folders}")
    return found


def android(suffix=".kt"):
    return sources(*(f"{module}/src/main" for module in ANDROID), suffix=suffix)


def names_outside(text, allowed):
    """The packages that a Kotlin file uses, in an import or written in full, and that are not allowed."""
    used = re.findall(r"(?<![\w.@])(?:androidx?|com|java|javax|kotlin|kotlinx|okhttp3|dagger|org)(?:\.\w+)+", re.sub(r"(?m)^package .*$", "", text))
    return sorted({name for name in used if not re.match(allowed, name)})


class GamesTest(unittest.TestCase):
    """B-BR-GAME-01: no network, account, location, advert, reward or download, no price, trust or coin."""

    ANDROID = re.compile(
        r"(?:kotlin|kotlinx\.coroutines|java\.(?:lang|text)|androidx\.(?:compose|activity|lifecycle))\."
        r"|android\.(?:graphics|view)\.|android\.content\.(?:Context|SharedPreferences|res\.Resources)\b"
        r"|com\.anpfuel\.domain\.games\.|com\.anpfuel\.app\.R\b|com\.anpfuel\.app\.ui\.(?:designsystem|theme)\."
        r"|com\.anpfuel\.app\.ui\.components\.(?:AnpScaffold|AnpTopAppBar)\b")
    FILE = re.compile(r"/(?:Games?[A-Z]\w*|(?:Cargo|Checkers|Domino|Solitaire|Tiles)[A-Z]\w*)\.swift$")
    SYSTEM = {"AnpFuelCore", "Foundation", "Observation", "SwiftUI", "UIKit"}
    LOOK = {"AbIcon", "AbastevoTheme", "CardPage", "HidesTabBar", "IosHaptics", "PageBackButton", "WeightedRow"}
    # Names that SwiftUI and Swift also have: a nested type of another file is not what the games use.
    COMMON = {"Content", "Context", "Layout", "Observation", "Result", "State"}
    REACH = re.compile(r"\b(?:URL\w*|NW[A-Z]\w*|CL[A-Z]\w*|GK[A-Z]\w*|GAD\w*|SK[A-Z]\w*|StoreKit|NSUbiquitous\w*|Keychain\w*)\b")

    def test_the_android_games_reach_only_the_drawing_and_their_own_rules(self):
        found = sources("app/src/main/kotlin/com/anpfuel/app/games", "domain/src/main/kotlin/com/anpfuel/domain/games")
        self.assertEqual({}, {name: extra for name, text in found.items() if (extra := names_outside(text, self.ANDROID))})

    def test_the_iphone_games_reach_only_the_drawing_and_their_own_rules(self):
        files = {name: re.sub(r'"(?:\\.|[^"\\])*"', '""', text) for name, text in sources("iosApp/Sources", suffix=".swift").items()}
        games = {name for name in files if self.FILE.search(name)}
        self.assertGreater(len(games), 30)
        declared = re.compile(r"\b(?:class|struct|enum|actor|protocol|typealias)\s+([A-Z]\w*)")
        own = {kind for name in games for kind in declared.findall(files[name])}
        others = {kind for name in files.keys() - games for kind in declared.findall(files[name])} - own - self.COMMON - self.LOOK
        for name in sorted(games):
            with self.subTest(name):
                self.assertEqual(set(), set(re.findall(r"(?m)^import (\w+)", files[name])) - self.SYSTEM)
                self.assertEqual(set(), others & set(re.findall(r"\b[A-Z]\w*", files[name])))
                self.assertEqual([], self.REACH.findall(files[name]))


class MapEngineTest(unittest.TestCase):
    """B-BR-MAP-14: one narrow adapter to the native engine, and nothing that could take its place in silence."""

    def test_the_types_of_the_engine_stay_in_the_adapter(self):
        # A drawing of the SDK is a resource of the app, not a native type.
        native = re.compile(r"\bapp\.organicmaps\.(?!sdk\.R\.)[\w.]+")
        self.assertEqual({}, {name: found for name, text in {**android(), **android(".java")}.items()
                              if not name.startswith("maps/engine/") and (found := native.findall(text))})

    def test_the_adapter_keeps_no_data_of_the_product(self):
        kept = re.compile(r"androidx\.room|SQLite\w*|DataStore|com\.anpfuel\.(?:data|application|app)\.")
        self.assertEqual({}, {name: found for name, text in {**sources("maps/engine/src/main"), **sources("maps/engine/src/main", suffix=".java")}.items()
                              if (found := kept.findall(text))})

    def test_no_other_map_is_in_the_app(self):
        other = re.compile(r"webview|maplibre|mapbox|osmdroid|play-services-maps|gms\.maps|libraries\.maps", re.I)
        builds = {name: (ROOT / name).read_text(encoding="utf-8") for name in (
            "settings.gradle.kts", "build.gradle.kts", "gradle/libs.versions.toml", *(f"{module}/build.gradle.kts" for module in ANDROID))}
        self.assertEqual({}, {name: found for name, text in {**android(), **android(".java"), **android(".xml"), **builds}.items()
                              if (found := other.findall(text))})

    def test_the_name_of_the_app_and_the_first_licence_stay(self):
        self.assertTrue('namespace = "com.anpfuel.app"' in (ROOT / "app/build.gradle.kts").read_text(encoding="utf-8"))
        self.assertTrue("MIT License" in (ROOT / "LICENSES/MIT-original.txt").read_text(encoding="utf-8"))


class PositionOfThePhoneTest(unittest.TestCase):
    """B-BR-LOC-04: the position lives in memory for one lookup; only the city is stored."""

    APP = "app/src/main/kotlin/com/anpfuel/app"
    LOOKUP = (f"{APP}/location/LocationPermissionHandler.kt", f"{APP}/location/DeviceCityFollowGate.kt",
              "application/src/main/kotlin/com/anpfuel/application/usecase/location/FollowDeviceCityUseCase.kt",
              "domain/src/main/kotlin/com/anpfuel/domain/discovery/DeviceProximityRule.kt",
              "domain/src/main/kotlin/com/anpfuel/domain/valueobject/DeviceLocation.kt",
              "data/src/main/kotlin/com/anpfuel/data/remote/DirectoryStationHttpClient.kt")
    PLACE = re.compile(r"latitude|longitude|\blat\b|\blon\b|\bfix\b|lastLookup|stationsAround|surroundings|DeviceLocation", re.I)

    def test_the_lookup_has_no_way_to_store_or_log(self):
        keeps = re.compile(r"SharedPreferences|DataStore|\w*Dao\b|room\.|SQLite\w*|SavedStateHandle|savedState|\bFile\w*\(|OutputStream"
                           r"|WorkManager|\bcache\(|\bLog\.|println|\bstore\b|Repository\b(?<!MunicipalityCatalogRepository)")
        self.assertEqual({}, {name: found for name in self.LOOKUP if (found := keeps.findall(code(ROOT / name)))})

    def test_no_log_line_of_the_app_names_a_place(self):
        lines = {}
        for name, text in {**android(), **android(".java")}.items():
            for call in re.finditer(r"\bLog\.\w+\(|\bprintln\(", text):
                line = text[call.start():text.index("\n", text.index(")", call.end()))]
                values = re.sub(r'"(?:\\.|[^"\\])*"', lambda said: " ".join(re.findall(r"\$\{[^}]*\}|\$\w+", said.group())), line)
                if self.PLACE.search(values):
                    lines[name] = line
        self.assertEqual({}, lines)

    def test_the_picker_never_saves_where_the_driver_is(self):
        text = code(ROOT / self.APP / "capture/CaptureOcrViewModel.kt")
        saved = re.findall(r"savedState\[[^\]]*\]\s*=.*|savedState\.set\(.*", text)
        self.assertGreater(len(saved), 5)
        self.assertEqual([], [line for line in saved if self.PLACE.search(line)])

    def test_the_city_follow_gives_the_position_to_the_nearby_read_only(self):
        text = code(ROOT / self.APP / "ui/home/HomeViewModel.kt")
        self.assertEqual(["handler"], re.findall(r"val fix = (\w+)\.getCurrentLocation\(\)", text))
        self.assertEqual(["follow.surroundings(fix)"], re.findall(r"[\w.]+\([^()]*\bfix\b[^()]*\)", text))
        self.assertEqual(2, len(re.findall(r"\bfix\b", text)))


class PurchaseTest(unittest.TestCase):
    """B-BR-STORE-01: an app sells only through the store of its phone, and the site never through a store."""

    # The pages of the site that the apps open by a fixed address. None of them sells.
    PAGES = {"", "/", "/app-novidades.json", "/empresas/", "/ia/", "/en/ai/", "/es/ia/", "/conectar/", "/excluir-conta/",
             "/ns/saved/1", "/privacidade/", "/regulamento-abastevo-coins/", "/termos/"}
    CHECKOUT = re.compile(r"stripe|asaas|paypal|mercado ?pago|pagseguro|PaymentsClient|PaymentSheet|PKPayment\w*|PassKit", re.I)

    def apps(self):
        return {**android(), **android(".xml"), **sources("iosApp/Sources", suffix=".swift")}

    def test_the_apps_hold_no_other_checkout(self):
        builds = {f"{module}/build.gradle.kts": (ROOT / module / "build.gradle.kts").read_text(encoding="utf-8") for module in ANDROID}
        self.assertEqual({}, {name: found for name, text in {**self.apps(), **builds}.items() if (found := self.CHECKOUT.findall(text))})

    def test_only_one_file_speaks_to_play_billing(self):
        found = [name for name, text in android().items() if "com.android.billingclient" in text]
        self.assertEqual(["data/src/main/kotlin/com/anpfuel/data/billing/PlayBillingGateway.kt"], found)

    def test_no_fixed_address_of_the_apps_is_a_page_that_sells(self):
        opened = {path for text in self.apps().values() for path in re.findall(r"https://(?:www\.)?abastevo\.com\.br(/[\w./-]*)?", text)}
        self.assertEqual(set(), opened - self.PAGES)

    def test_no_price_of_a_plan_is_written_in_the_apps(self):
        texts = {str(path.relative_to(ROOT)): path.read_text(encoding="utf-8") for path in sorted((ROOT / "app/src/main/res").glob("values*/*premium*.xml"))}
        catalog = json.loads((ROOT / "iosApp/Sources/AnpFuelShell/Localizable.xcstrings").read_text(encoding="utf-8"))["strings"]
        iphone = {key: json.dumps(entry, ensure_ascii=False) for key, entry in catalog.items() if "premium" in key}
        self.assertTrue(len(texts) >= 32 and len(iphone) > 50, (len(texts), len(iphone)))
        texts.update(iphone)
        self.assertEqual({}, {name: found for name, text in texts.items() if (found := re.findall(r"(?:R\$|US\$|€)\s?\d[\d.,]*", text))})

    def test_the_site_never_sells_through_a_store(self):
        store = re.compile(r"getDigitalGoodsService|DigitalGoods|PaymentRequest\b|play\.google\.com/billing|StoreKit")
        self.assertEqual({}, {name: found for name, text in sources("landing/src", suffix=".ts").items() if (found := store.findall(text))})


if __name__ == "__main__":
    unittest.main()
