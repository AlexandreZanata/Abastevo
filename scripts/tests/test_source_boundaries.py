"""What a part of the apps may not reach, read from its sources. A rule that
says "never" is broken by one new line, and no screen shows it. Runs in the
quick verification, without Gradle and without a Mac."""
import json
import os
import pathlib
import re
import unittest
import xml.etree.ElementTree as ElementTree

ROOT = pathlib.Path(__file__).resolve().parents[2]
ANDROID = ("app", "application", "data", "domain", "maps/engine")


# A text comes first: the type "*/*" of a file picker begins no comment.
COMMENT = re.compile(r'''(""".*?"""|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*')|/\*.*?\*/|(?<!:)//[^\n]*''', re.S)


def code(path):
    """The source without its comments."""
    return COMMENT.sub(lambda found: found.group(1) or "", path.read_text(encoding="utf-8"))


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


class FreeFlowNoticeTest(unittest.TestCase):
    """B-BR-ROAD-08: a gantry is announced on every phone screen with a toll, and only the operator takes the payment."""

    ROAD = "app/src/main/kotlin/com/anpfuel/app/ui/roadcost"
    SCREENS = {"TollDetailSheet.kt": "toll.kind == TollKind.FREE_FLOW", "TripCalculatorScreen.kt": "tolls.hasFreeFlow",
               "RouteTollsSection.kt": "summary.hasFreeFlow"}

    def test_every_screen_of_a_toll_shows_the_notice_when_there_is_a_gantry(self):
        found = {pathlib.Path(name).name: re.findall(r"if \((.+)\) \{\s*RoadCard \{ FreeFlowNotice\((.+)\) \}", text)
                 for name, text in android().items() if "FreeFlowNotice(" in text and "fun FreeFlowNotice(" not in text}
        self.assertEqual(self.SCREENS, {name: uses[0][0] for name, uses in found.items() if len(uses) == 1})
        for name, uses in found.items():
            self.assertRegex(uses[0][1], r"freeFlowDueDays, .*(?:selection\.operator|freeFlowOperators)", name)

    def test_the_three_screens_of_the_iphone_do_the_same(self):
        texts = sources("iosApp/Sources/AnpFuelShell", suffix=".swift")
        found = {pathlib.Path(name).name: re.findall(r"if (.+) \{\s*FormCard\(spacing: 8\) \{\s*FreeFlowNotice\(\s*dueDays: \S+\.freeFlowDueDays, operators: (\S+)", text)
                 for name, text in texts.items() if "FreeFlowNotice(" in text}
        self.assertEqual({"TollDetailSheet.swift": [("toll.kind == .freeFlow", "selection.roadOperator.map")],
                          "TripCalculatorViews.swift": [("tolls.hasFreeFlow", "tolls.freeFlowOperators(result.directory)")],
                          "RouteTollsSection.swift": [("summary.hasFreeFlow", "summary.freeFlowOperators(state.directory))")]}, found)
        notice = re.search(r"struct FreeFlowNotice: View \{.*?\n\}\n", texts["iosApp/Sources/AnpFuelShell/RoadCostViews.swift"], re.S)[0]
        self.assertEqual({"title", "body", "body_no_days", "pay"}, set(re.findall(r"android\.road_free_flow_(\w+)", notice)))
        self.assertIn("if let address = company.paymentUrl, let page = URL(string: address) {", notice)
        self.assertEqual(["page"], re.findall(r"openURL\((\w+)\)", notice))

    def test_the_help_button_calls_the_operator_of_the_toll(self):
        android_sheet = code(ROOT / self.ROAD / "TollDetailSheet.kt")
        self.assertRegex(android_sheet, r"selection\.operator\?\.phone\?\.let \{ phone ->\s*Button\(\s*onClick = \{ context\.dial\(phone\) \}")
        apple_sheet = code(ROOT / "iosApp/Sources/AnpFuelShell/TollDetailSheet.swift")
        self.assertIn("if let phone = selection.roadOperator?.phone { TollHelpButton(phone: phone) }", apple_sheet)

    def test_the_deadline_that_the_data_brings_is_thirty_days(self):
        self.assertIn("free_flow_due_days: 30,", code(ROOT / "tools/station-prep/src/road/operators.rs"))

    def test_the_notice_says_no_booth_and_the_deadline_and_links_only_to_the_operator(self):
        text = code(ROOT / self.ROAD / "RoadCostComponents.kt")
        notice = re.search(r"internal fun FreeFlowNotice\(.*?\n\}\n", text, re.S)[0]
        self.assertEqual(["road_free_flow_title", "road_free_flow_body", "road_free_flow_body_no_days", "road_free_flow_pay"], re.findall(r"R\.string\.(\w+)", notice))
        self.assertIn("if (dueDays != null) stringResource(R.string.road_free_flow_body, dueDays)", notice)
        self.assertEqual(["context.openOfficialPage(url)"], re.findall(r"onClick = \{ (.*?) \}", notice))
        self.assertEqual(["operator.paymentUrl?.let { url ->"], re.findall(r"\S+ \{ url ->", notice))

    def test_every_language_has_the_booth_the_days_and_the_official_channel(self):
        folders = sorted(path.parent for path in (ROOT / "app/src/main/res").glob("values*/road_tolls.xml"))
        self.assertEqual(8, len(folders))
        seen = {}
        for folder in folders:
            texts = dict(re.findall(r'<string name="(road_free_flow_\w+)">(.*?)</string>', (folder / "road_tolls.xml").read_text(encoding="utf-8")))
            self.assertEqual({"road_free_flow_title", "road_free_flow_body", "road_free_flow_body_no_days", "road_free_flow_pay"}, set(texts), folder.name)
            self.assertEqual(1, texts["road_free_flow_body"].count("%1$d"), folder.name)
            self.assertEqual(2, sum("Abastevo" in texts[name] for name in ("road_free_flow_body", "road_free_flow_body_no_days")), folder.name)
            seen[folder.name] = texts
        for folder, words in {"values": ("without a booth", "official channel", "does not collect tolls"),
                              "values-pt-rBR": ("sem cabine", "canal oficial", "não recebe pedágio")}.items():
            self.assertIn(words[0], seen[folder]["road_free_flow_title"])
            for word in words[1:]:
                self.assertIn(word, seen[folder]["road_free_flow_body"])

    def test_the_road_screens_ask_for_no_plate_and_take_no_payment(self):
        plate = re.compile(r"(?i)licen[cs]e.?plate|\bplacas?\b|(?<![a-z])plate(?:number|text)?\b|stripe|PaymentRequest|BillingClient")
        folders = (self.ROAD, "domain/src/main/kotlin/com/anpfuel/domain/roadcost", "data/src/main/kotlin/com/anpfuel/data/roadcost")
        self.assertEqual({}, {name: found for name, text in sources(*folders).items() if (found := plate.findall(text))})


class FuelingSwitchTest(unittest.TestCase):
    """B-BR-EMP-460: the switch of the company fuelings hides the entry, and what waits on the phone is still delivered."""

    SCREEN = "app/src/main/kotlin/com/anpfuel/app/ui/enterprise/EnterpriseContextScreen.kt"

    def test_the_only_way_in_is_the_card_behind_the_switch(self):
        text = android()[self.SCREEN]
        self.assertEqual(1, text.count("BuildConfig.ENTERPRISE_FUELING_UI_ENABLED"))
        card = re.search(r"if \(BuildConfig\.ENTERPRISE_FUELING_UI_ENABLED\) FuelingsHomeCard\(onOpen = \{\n(.*?)\n {20}\}\)\n", text, re.S)[1]
        self.assertIn("showFuelings = true", card)
        uses = {name: found for name, source in android().items() if (found := len(re.findall(r"(?<!fun )\bFuelings(?:HomeCard)\(", source)))}
        self.assertEqual({self.SCREEN: 1}, uses)
        # The other place only puts back a fueling that was open when Android closed the app for the camera.
        outside = text.replace(card, "")
        self.assertEqual(1, outside.count("showFuelings = true"))
        self.assertRegex(outside, r"ReceiptEditor\.Area\.FUELING -> \{[^}]*showFuelings = true\n")

    def test_nothing_that_delivers_reads_a_switch_of_a_screen(self):
        readers = {name for name, text in android().items() if re.search(r"ENTERPRISE_\w+_UI_ENABLED", text)}
        self.assertEqual([], sorted(name for name in readers if "/app/ui/" not in name))
        self.assertEqual({self.SCREEN}, {name for name in readers if "ENTERPRISE_FUELING_UI_ENABLED" in android()[name]})


class CommunityOrderTest(unittest.TestCase):
    """B-BR-FOR-01: on Comunidade the contribution of a price comes first, the forum after it, and the feed last."""

    UI = "app/src/main/kotlin/com/anpfuel/app/ui"
    SHELL = "iosApp/Sources/AnpFuelShell"

    def order(self, text, *names):
        """Each name once, in this order, and the first one before everything else of the block."""
        self.assertEqual([1] * len(names), [text.count(name) for name in names], names)
        places = [text.index(name) for name in names]
        self.assertEqual(sorted(places), places, names)
        return places

    def test_the_android_screen(self):
        text = code(ROOT / self.UI / "community/CommunityScreen.kt")
        page = text[text.index("LazyColumn(Modifier.fillMaxSize()"):]
        on, off = re.match(r"LazyColumn\([^{]*\{\s*if \(withCoins != null\) \{\n(.*?)\n {12}\} else \{\n(.*?)\n {12}\}\n", page, re.S).groups()
        self.assertEqual(0, self.order(on.strip(), "communityCoins(", "ForumEntryRow(")[0])
        self.order(off, "ContributePriceCard(onContribute = { onNavigate(Routes.CAPTURE) })", "ForumCommunityCard(")
        self.assertRegex(off, r"^\s*item \{\s*ContributePriceCard\(")
        self.order(page, "ForumCommunityCard(onExplore", "R.string.feed_prices_title")
        self.assertIn("onLocationClick = { onNavigate(Routes.LOCATION) }", text[:text.index("LazyColumn(Modifier.fillMaxSize()")])
        coins = code(ROOT / self.UI / "coins/CommunityCoinsSection.kt")
        section = re.search(r"fun LazyListScope\.communityCoins\(.*?\n\) \{\n(.*?)\n\}\n", coins, re.S)[1]
        first = re.findall(r"(?m)^ {4}item\(key = \"([\w-]+)\"\) \{\n(.*?)^ {4}\}", section, re.S)[0]
        self.assertEqual("coins-hero", first[0])
        self.assertEqual(["Routes.capture(hero.stationId)", "Routes.CAPTURE"], re.findall(r"onContribute = \{ onNavigate\((.*?)\) \}\)", first[1]))
        self.assertLess(section.index('"coins-hero"'), section.index("if (tab.board.rows"))

    def test_the_iphone_screen(self):
        text = code(ROOT / self.SHELL / "CommunityFeedViews.swift")
        page = re.search(r"VStack\(alignment: \.leading, spacing: 12\) \{\n(.*?)\n {16}\}\n", text, re.S)[1]
        self.assertEqual(0, self.order(page.strip(), "entries", "feedHeading", "CommunityPriceFeed(")[0])
        on, off = re.search(r"private var entries: some View \{\s*if let tab = [\w.]+ \{\n(.*?)\n {8}\} else \{\n(.*?)\n {8}\}\n", text, re.S).groups()
        self.assertEqual(0, self.order(on.strip(), "CommunityCoinsSection(", "android.forum_card_title")[0])
        self.assertEqual(0, self.order(off.strip(), "ContributePriceCard {", "ForumEntryCard {")[0])
        coins = code(ROOT / self.SHELL / "CommunityCoinsViews.swift")
        body = coins[coins.index("struct CommunityCoinsSection: View {"):].split("var body: some View {", 1)[1]
        self.assertEqual("hero", body.split()[0])


class WordsOfTheRulesTest(unittest.TestCase):
    """BR-CLAIM-034, BR-CHECK-015 and B-BR-MAP28-02: the words that a rule asks for, in every language of both phones."""

    SHELL = "iosApp/Sources/AnpFuelShell"
    LANGUAGES = {"en": "values", "pt-BR": "values-pt-rBR", "es": "values-es", "de": "values-de", "fr": "values-fr",
                 "ja": "values-ja", "ru": "values-ru", "zh-Hans": "values-zh-rCN"}

    def texts(self, name, file="strings.xml"):
        """The text of a resource in the eight languages, after asking that the iPhone has the same words."""
        android = {language: ElementTree.parse(ROOT / f"app/src/main/res/{folder}/{file}").find(f"string[@name='{name}']").text
                   for language, folder in self.LANGUAGES.items()}
        catalog = json.loads((ROOT / self.SHELL / "Localizable.xcstrings").read_text(encoding="utf-8"))["strings"]
        iphone = {language: entry["stringUnit"]["value"] for language, entry in catalog[f"android.{name}"]["localizations"].items()}
        self.assertEqual(android, iphone)
        return android

    def rule(self, document, name):
        """The first sentence between quotes in the text of a rule."""
        text = (ROOT / document).read_text(encoding="utf-8")
        return re.search(rf'(?m)^- \*\*{name} [^"\n]*"([^"]+)"', text)[1]

    def assert_says(self, texts, words):
        self.assertEqual(texts.keys(), words.keys())
        for language, expected in words.items():
            for word in expected:
                self.assertIn(word, texts[language].lower(), language)

    def test_the_badge_names_the_representative_and_nothing_else(self):
        badge = self.texts("station_profile_verified")
        self.assertEqual(self.rule("docs/enterprise/modules/station-claims.md", "BR-CLAIM-034"), badge["pt-BR"])
        self.assert_says(badge, {"en": ["company representative"], "pt-BR": ["representante da empresa"], "es": ["representante de la empresa"],
                                 "de": ["vertreter des unternehmens"], "fr": ["représentant de l’entreprise"], "ja": ["会社の代表者"],
                                 "ru": ["представитель компании"], "zh-Hans": ["企业代表"]})
        # One text for every station: no screen builds another one, with a plan, a fuel or a price in it.
        drawn = {name: re.findall(r".*R\.string\.station_profile_verified\b.*", text) for name, text in android().items()
                 if "R.string.station_profile_verified" in text}
        self.assertEqual({"app/src/main/kotlin/com/anpfuel/app/ui/stationprofile/StationProfileScreen.kt",
                          "app/src/main/kotlin/com/anpfuel/app/ui/stations/StationPageScreen.kt"}, set(drawn))
        for name, lines in drawn.items():
            self.assertEqual(1, len(lines), name)
            self.assertRegex(code(ROOT / name), r"is ProfileBadge\.Verified(?:\) \{\s*Text\(stringResource\(| -> )R\.string\.station_profile_verified\b")
        iphone = {name: text for name, text in sources(self.SHELL, suffix=".swift").items() if "android.station_profile_verified" in text}
        self.assertEqual({f"{self.SHELL}/StationBusinessProfileViews.swift", f"{self.SHELL}/StationPageViews.swift"}, set(iphone))
        for name, text in iphone.items():
            self.assertEqual(1, text.count("android.station_profile_verified"), name)
            self.assertRegex(text, r'(?:profile\.verifiedRepresentation \?|if isVerified \{ Text\() ?String\(localized: "android\.station_profile_verified"\)')

    def test_the_description_of_an_incident_has_its_sentence_right_above(self):
        sentence = self.texts("enterprise_incident_privacy", "enterprise_trips.xml")
        self.assertEqual(self.rule("docs/enterprise/modules/maintenance.md", "BR-CHECK-015"), sentence["pt-BR"])
        self.assert_says(sentence, {"en": ["vehicle", "load", "health"], "pt-BR": ["veículo", "carga", "saúde"], "es": ["vehículo", "carga", "salud"],
                                    "de": ["fahrzeug", "ladung", "gesundheit"], "fr": ["véhicule", "chargement", "santé"], "ja": ["車両", "積荷", "健康"],
                                    "ru": ["транспортным средством", "грузом", "здоровье"], "zh-Hans": ["车辆", "货物", "健康"]})
        form = code(ROOT / "app/src/main/kotlin/com/anpfuel/app/ui/enterprise/trip/TripIncident.kt")
        self.assertRegex(form, r"Text\(stringResource\(R\.string\.enterprise_incident_privacy\)[^\n]*\n\s*OutlinedTextField\(description,")
        iphone = code(ROOT / self.SHELL / "EnterpriseTripViews.swift")
        self.assertRegex(iphone, r'Text\(String\(localized: "android\.enterprise_incident_privacy"\)\)[^\n]*\n\s*FormField\(String\(localized: "android\.enterprise_incident_description"\)')

    def test_an_electric_trip_says_what_it_does_not_promise(self):
        self.assert_says(self.texts("ev_no_live"), {
            "en": ["live availability", "reservation", "power and arrival are not guaranteed"],
            "pt-BR": ["disponibilidade ao vivo", "reserva", "a potência e a chegada não são garantidas"],
            "es": ["disponibilidad en vivo", "reserva", "la potencia y la llegada no están garantizadas"],
            "de": ["live-verfügbarkeit", "reservierung", "leistung und ankunft sind nicht garantiert"],
            "fr": ["disponibilité en direct", "réservation", "la puissance et l’arrivée ne sont pas garanties"],
            "ja": ["リアルタイムの空き状況", "予約", "出力と到着は保証されません"],
            "ru": ["занятости", "бронирования", "мощность и прибытие не гарантируются"],
            "zh-Hans": ["实时可用性", "预约", "不保证功率和到达"]})
        above = {language: ElementTree.parse(ROOT / f"app/src/main/res/{folder}/strings.xml").find("string[@name='ev_assumptions']").text
                 for language, folder in self.LANGUAGES.items()}
        catalog = json.loads((ROOT / self.SHELL / "Localizable.xcstrings").read_text(encoding="utf-8"))["strings"]
        iphone = {language: entry["stringUnit"]["value"] for language, entry in catalog["ev.trip.assumptions"]["localizations"].items()}
        roads = {"en": ["traffic", "elevation"], "pt-BR": ["trânsito", "elevação"], "es": ["tráfico", "elevación"], "de": ["verkehr", "höhenlage"],
                 "fr": ["trafic", "relief"], "ja": ["交通", "標高"], "ru": ["проб", "рельеф"], "zh-Hans": ["交通", "海拔"]}
        self.assert_says(above, roads)
        self.assert_says(iphone, roads | {"pt-BR": ["trânsito", "relevo"], "es": ["tráfico", "desnivel"], "de": ["verkehr", "steigungen"]})
        section = code(ROOT / "app/src/main/kotlin/com/anpfuel/app/ui/map/EvTripSection.kt")
        # Under every plan, and not behind a condition: four spaces are the first level of the function.
        plan = re.search(r"private fun PlanContent\(.*?\n\) \{\n(.*?)\n\}\n", section, re.S)[1]
        self.assertRegex(plan, r"(?m)^ {4}Text\(stringResource\(R\.string\.ev_no_live\)")
        self.assertRegex(section, r"(?m)^ {8}Text\(stringResource\(R\.string\.ev_assumptions\)")
        page = code(ROOT / self.SHELL / "EvCatalogViews.swift")
        notes = re.search(r"private func planNotes\(.*?\n        Group \{\n(.*?)\n        \}\n", page, re.S)[1]
        self.assertRegex(notes, r'(?m)^ {12}Text\(String\(localized: "android\.ev_no_live"\)\)')
        self.assertRegex(page, r"(?m)^ {8}planNotes\(plan\)")
        self.assertRegex(page, r'(?m)^ {12}Text\(String\(localized: "ev\.trip\.assumptions"\)\)')
        # What the result has to show, known or not.
        for name in ("route", "stop", "arrival_soc", "target_soc", "charge_energy", "charge_time", "charge_cost", "tariff", "power", "final_arrival",
                     "alternative", "alternative_arrival", "no_alternative", "operation_unknown", "provenance_static", "provenance_community",
                     "access_unknown", "hours_unknown", "report_unknown"):
            self.assertRegex(section, rf"R\.string\.ev_{name}\b")
            self.assertIn(f'"android.ev_{name}"', page)


def android_text(name):
    """A text of Android in each of its languages."""
    line = re.compile(rf'<string name="{name}"[^>]*>(.*?)</string>', re.S)
    found = {path.parent.name: text.group(1) for path in sorted((ROOT / "app/src/main/res").glob("values*/*.xml"))
             if (text := line.search(path.read_text(encoding="utf-8")))}
    if len(found) != 8:
        raise AssertionError(f"{name} is in {sorted(found)}")
    return found


class SourceOfThePricesTest(unittest.TestCase):
    """BR-009: a screen with prices of the survey names the ANP, and the settings open its official page."""

    LINK = "AnpSourceLink"
    ANDROID = {
        "home/HomeScreen.kt": "home_source_anp", "home/HomeSavings.kt": "home_savings_source", "home/SavingsSheet.kt": "home_savings_source",
        "history/HistoryScreen.kt": LINK, "stations/StationsScreen.kt": LINK, "stations/StationDetailSheet.kt": LINK,
        "stations/StationPageScreen.kt": "station_detail_anp_title", "stations/StationComparisonSheet.kt": "anp_comparison_source",
        "map/StationPanel.kt": LINK, "map/MapControlsCard.kt": "map_source_anp", "master/MasterExploreScreen.kt": "master_explore_survey_note",
        "notifications/WeeklyNoticeSheet.kt": "radar_official_heading", "notifications/PriceRadarUi.kt": "radar_intro",
        "roadcost/RouteTollsSection.kt": "road_fuel_basis", "roadcost/TripCalculatorScreen.kt": "road_prefilled",
    }
    # What the screens above draw inside them, under their own line.
    PARTS = {"home/HomeDiscoveryCards.kt", "stations/PersonalDiscounts.kt", "components/FuelPriceCard.kt", "components/StationPriceRow.kt"}
    IPHONE = {
        "ExploreTabViews.swift": "home_source_anp", "HomeSavingsCard.swift": "home_savings_source", "PriceHistoryViews.swift": LINK,
        "StationsPageView.swift": LINK, "StationPageViews.swift": "station_detail_anp_title", "StationComparisonSheet.swift": "anp_comparison_source",
        "MapStationPanels.swift": "prices_anp_attribution", "MapPanelLook.swift": "map_source_anp", "WeeklyNoticeSheet.swift": "radar_official_heading",
        "PriceRadarViews.swift": "radar_intro", "RouteTollsSection.swift": "road_fuel_basis", "TripCalculatorViews.swift": "road_prefilled",
    }
    UI = "app/src/main/kotlin/com/anpfuel/app/ui"

    def test_every_android_screen_with_these_prices_names_the_source(self):
        files = {name.removeprefix(self.UI + "/"): text for name, text in sources(self.UI).items()}
        for name, text in self.ANDROID.items():
            with self.subTest(name):
                self.assertIn("AnpSourceLink()" if text == self.LINK else f"R.string.{text}", files[name])
        drawn = {name for name, text in files.items() if "@Composable" in text and re.search(r"\b(?:Average|Station)PriceUiModel\b", text)}
        self.assertEqual(set(), drawn - self.ANDROID.keys() - self.PARTS)
        self.assertIn("R.string.prices_anp_attribution", files["components/AnpSourceLink.kt"])

    def test_every_iphone_screen_with_these_prices_names_the_source(self):
        for name, text in self.IPHONE.items():
            with self.subTest(name):
                self.assertRegex(code(ROOT / "iosApp/Sources/AnpFuelShell" / name), r"\bAnpSourceLink\(" if text == self.LINK else rf'"android\.{text}"')

    def test_the_words_name_the_anp_in_every_language(self):
        iphone = json.loads((ROOT / "iosApp/Sources/AnpFuelShell/Localizable.xcstrings").read_text(encoding="utf-8"))["strings"]
        for name in sorted({"prices_anp_attribution", *self.ANDROID.values()} - {self.LINK}):
            for language, text in android_text(name).items():
                with self.subTest(name, language=language):
                    self.assertRegex(text, r"(?<![A-Za-z])ANP(?![A-Za-z])")
            if name in self.IPHONE.values():
                words = iphone["android." + name]["localizations"]
                self.assertEqual([], [language for language, text in words.items() if "ANP" not in json.dumps(text)])

    def test_the_settings_open_the_official_page(self):
        page = "https://www.gov.br/anp/"
        self.assertEqual(set(), {url for url in android_text("anp_official_url").values() if not url.startswith(page)})
        settings = code(ROOT / self.UI / "settings/SettingsScreen.kt")
        row = settings[settings.index("R.string.settings_anp_attribution_link"):][:500]
        self.assertRegex(row, r"(?s)onClick = \{.*ACTION_VIEW.*R\.string\.anp_official_url")
        self.assertIn(f'anpOfficialSourceUrl = "{page}', code(ROOT / "iosApp/Sources/AnpFuelCore/DomainModels.swift"))
        self.assertRegex(code(ROOT / "iosApp/Sources/AnpFuelShell/SettingsPageViews.swift"),
                         r'(?s)settings_anp_attribution_link".{0,400}anpOfficialSourceUrl|anpOfficialSourceUrl.{0,400}settings_anp_attribution_link"')


class RouteOfACompanyTripTest(unittest.TestCase):
    """BR-ROUTE-009 and BR-ROUTE-023, for the server, the panel and Android. The iPhone asks Apple Maps for its routes."""

    ROUTES = re.compile(r"(?i)\b(?:osrm|valhalla|graphhopper|openrouteservice|brouter|mapbox|tomtom|maps\.googleapis|routes\.googleapis)\b")
    # The server finds the address of a station of the public directory, never of a company.
    PLACES = re.compile(r"(?i)\b(?:nominatim|geocod\w*)\b")
    COMPANY = ("app/src/main/kotlin/com/anpfuel/app/ui/enterprise", "application/src/main/kotlin/com/anpfuel/application/enterprise",
               "data/src/main/kotlin/com/anpfuel/data/enterprise", "domain/src/main/kotlin/com/anpfuel/domain/enterprise")

    def test_the_server_computes_no_route(self):
        found = {name: text for name, text in sources("backend/internal", "backend/cmd", suffix=".go").items() if not name.endswith("_test.go")}
        self.assertEqual({}, {name: names for name, text in found.items() if (names := self.ROUTES.findall(text))})
        tracking = {name: text for name, text in found.items() if name.startswith("backend/internal/modules/tracking/")}
        self.assertEqual([], [name for name, text in tracking.items() if '"net/http"' in text and "/adapters/http/" not in name])
        command = tracking["backend/internal/modules/tracking/application/route_plan.go"]
        for field in ("EngineID", "MapDataVersion", "DistanceMetres", "DurationSeconds", "Line", "ComputedAt"):
            self.assertRegex(command, rf"\b{field}:\s+c\.Computation\.{field},")

    def test_android_asks_only_its_own_engine(self):
        planners = {name for name, text in android().items() if re.search(r"\boverride fun buildRoute\(", text)}
        self.assertTrue(planners)
        self.assertEqual(set(), {name for name in planners if not name.startswith("maps/engine/")})

    def test_every_map_shows_openstreetmap(self):
        screens = {name for name, text in android().items() if re.search(r"(?<!fun )(?<!\w)MapHost\(", text) and not name.startswith("maps/engine/")}
        ui = "app/src/main/kotlin/com/anpfuel/app/"
        # The graph keeps one map alive under the map page, which draws its own controls over it.
        self.assertEqual({ui + "navigation/AnpNavGraph.kt", ui + "ui/map/MapScreen.kt"}, screens)
        # Straight in the page, under no condition.
        page = code(ROOT / ui / "ui/map/MapBottomControls.kt")
        self.assertRegex(page, r'\n {8}Surface\(\n {12}modifier = Modifier\.padding\(start = 12\.dp\)\.testTag\("map-attribution"\)')
        self.assertIn("R.string.map_attribution", page)
        self.assertIn("MapBottomControls(", code(ROOT / ui / "ui/map/MapScreen.kt"))
        trip = code(ROOT / ui / "ui/enterprise/trip/TripRouteCard.kt")
        self.assertRegex(trip, r"\n {8}Text\(\n {12}text = stringResource\(R\.string\.enterprise_route_attribution\)")
        for name in ("map_attribution", "enterprise_route_attribution"):
            self.assertEqual([], [language for language, text in android_text(name).items() if "OpenStreetMap" not in text])
        self.assertIn("© OpenStreetMap contributors", code(ROOT / "business-web/src/mapport.ts"))

    def test_the_code_of_a_company_knows_no_other_service(self):
        files = {**sources(*self.COMPANY), **sources("business-web/src", suffix=".ts"),
                 **sources("backend/internal/modules/tracking", "backend/internal/modules/orgsync", suffix=".go")}
        hosts = {name: found for name, text in files.items() if not name.endswith("_test.go")
                 if (found := set(re.findall(r"(?:https?|wss?)://([\w-]+(?:\.[\w-]+)+)", text)))}
        self.assertEqual({self.COMPANY[0] + "/EnterprisePanelBrowser.kt": {"abastevo.com.br"},
                          "business-web/src/googleidentity.ts": {"accounts.google.com"}}, hosts)
        self.assertEqual({}, {name: names for name, text in files.items() if (names := self.ROUTES.findall(text) + self.PLACES.findall(text))})


class TripGuideTest(unittest.TestCase):
    UI = ROOT / "app/src/main/kotlin/com/anpfuel/app/ui"

    def test_private_legs_have_no_intent_coordinates_or_recovery(self):
        service = code(self.UI / "map/GuidanceService.kt")
        start = service.split("fun privateStartIntent(", 1)[1].split("fun voiceIntent(", 1)[0]
        self.assertNotRegex(start, r"latitude|longitude|points|label|partition|membership|tripId")
        self.assertIn("if (privateLeg == null && !recovery.save(owner, request))", service)
        self.assertIn("if (privateLeg != null) recovery.clear()", service)

    def test_private_stop_labels_stay_out_of_the_personal_toll_plan_and_app_switcher(self):
        screen = code(self.UI / "map/MapScreen.kt")
        self.assertIn("if (routeUi.tripPreview) {", screen)
        self.assertIn("SecureAccountWindow()", screen)
        self.assertIn("LifecycleEventEffect(androidx.lifecycle.Lifecycle.Event.ON_STOP)", screen)
        self.assertIn('routeTolls?.onRoute(routeUi.preview, "", "")', screen)
        self.assertIn('routeTolls?.onRoute(null, "", "")', screen)

    def test_only_a_confirmed_trip_arrival_writes_the_journal(self):
        overlay = code(self.UI / "map/MapRouteOverlay.kt")
        service = code(self.UI / "map/GuidanceService.kt")
        self.assertNotIn(".confirmArrival(", service)
        self.assertIn(".confirmArrival(", overlay)
        self.assertIn("R.string.enterprise_route_arrival_confirm", overlay)
        self.assertIn(".quickStop(", overlay)
        self.assertIn("TripGuideJournal.pending(", code(self.UI / "enterprise/trip/TripScreen.kt"))


class LocationProvidersTest(unittest.TestCase):
    APP = ROOT / "app/src/main/kotlin/com/anpfuel/app"

    def test_foreground_services_and_route_origin_never_subscribe_to_android(self):
        for file in ("ui/enterprise/tracking/OrganizationTrackingService.kt", "ui/map/GuidanceService.kt",
                     "ui/map/TripRecordingService.kt", "ui/driver/work/DriverGpsService.kt", "ui/map/RouteCurrentFix.kt",
                     "location/LocationPermissionHandler.kt"):
            with self.subTest(file=file):
                service = code(self.APP / file)
                self.assertNotIn("android.location.", service)
                self.assertNotIn("requestLocationUpdates(", service)
                self.assertNotIn("getLastKnownLocation(", service.replace("fun getLastKnownLocation(", ""))

    def test_engine_exposes_no_provider_location(self):
        port = code(ROOT / "maps/engine/src/main/kotlin/com/anpfuel/maps/engine/MapEngine.kt")
        self.assertNotIn("android.location", port)
        self.assertIn("fun lastMapLocation(): MapPosition?", port)

    def test_navigation_and_recording_use_the_same_owner_and_different_leases(self):
        for file, lease in (("AnpFuelApplication.kt", "record"), ("ui/map/GuidanceService.kt", "guide")):
            service = code(self.APP / file)
            self.assertIn("ForegroundLocations.forApp(", service)
            self.assertIn(f".{lease}(", service)
        tracking = code(self.APP / "ui/enterprise/tracking/OrganizationTrackingService.kt")
        self.assertIn("OrganizationTrackingHost.installed?.positions", tracking)
        self.assertIn("positions.record(precise = precision == LocationPermission.PRECISE)", tracking)
        self.assertNotIn("ForegroundLocations", tracking)
        self.assertNotIn(".guide(", tracking)
        self.assertNotIn(".enterprise.", code(self.APP / "location/ForegroundLocations.kt"))


class PublicExplorationTest(unittest.TestCase):
    APP = ROOT / "app/src/main"

    def test_rankings_and_official_records_share_public_navigation_and_controls(self):
        base = self.APP / "kotlin/com/anpfuel/app"
        nav = code(base / "navigation/AnpNavGraph.kt")
        for feature, screen, route in (("master", "MasterExplore", "MASTER_EXPLORE"),
                                       ("occurrence", "OccurrenceExplorer", "OCCURRENCE_EXPLORER")):
            with self.subTest(screen=screen):
                folder = base / "ui" / feature
                ui = code(folder / f"{screen}Screen.kt")
                vm = code(folder / f"{screen}ViewModel.kt")
                route_code = nav.split(f"composable(Routes.{route})", 1)[1].split("composable(", 1)[0]
                self.assertIn(f"{screen}Screen(", route_code)
                # This exception reports an unknown catalog city, independent of account access.
                access = vm.replace("import com.anpfuel.domain.premium.PremiumValidationException", "")
                access = access.replace("catch (_: PremiumValidationException)", "")
                self.assertNotRegex(ui + access + route_code, r"(?i)paywall|premium|subscription|entitlement|paidPlan")
                for component in ("AnpScaffold(", "AnpTopAppBar(", "MaterialTheme.typography.", "AnpContainerDefaults.", "stringResource("):
                    self.assertIn(component, ui)
        self.assertIn("onOpenOccurrences = { navController.navigate(Routes.OCCURRENCE_EXPLORER)", nav)
        self.assertEqual(1, ui.count("ModalBottomSheet("))
        self.assertIn("if (showSheet)", ui)
        self.assertIn("R.string.occurrence_refresh", ui)
        self.assertIn("viewModel::refresh", ui)
        self.assertIn("R.string.occurrence_load_more", ui)
        self.assertIn("filterSummary(", ui)

    def test_no_locale_promises_a_fixed_fifteen_second_refresh(self):
        locales = list((self.APP / "res").glob("values*/strings_occurrence.xml"))
        self.assertGreaterEqual(len(locales), 8)
        for file in locales:
            entries = {el.get("name") for el in ElementTree.parse(file).findall("string")}
            self.assertTrue({"occurrence_refresh", "occurrence_load_more"}.issubset(entries), file)
        for file in (self.APP / "res").glob("values*/*.xml"):
            for el in ElementTree.parse(file).findall("string"):
                if re.search("refresh|occurrence|master_explore|update_interval|auto_update", el.get("name", "")):
                    self.assertNotRegex("".join(el.itertext()), r"(?i)\b15\s*(?:s\b|sec|seg|sek|сек|秒)", file)


class GamesForTiredEyesTest(unittest.TestCase):
    """B-BR-GAME-06: large touch places, words under icons, nothing by colour alone and one clock only."""

    ANDROID = "app/src/main/kotlin/com/anpfuel/app/games"
    IPHONE = "iosApp/Sources/AnpFuelShell"

    def test_iphone_game_bar_has_a_48_point_touch_target(self):
        chrome = code(ROOT / self.IPHONE / "GameChrome.swift")
        button = chrome.split("struct GameBarButton: View {", 1)[1].split("\n}", 1)[0]
        self.assertRegex(button, r"(?s)Button\(action: action\).*?\.frame\(width: 48, height: 48\).*?\.contentShape\(Rectangle\(\)\)")
        self.assertIn(".accessibilityLabel(label)", button)
        self.assertIn(".accessibilityIdentifier(tag)", button)

    def test_every_button_of_android_has_48_dp(self):
        sizes = {}
        for name, text in sources(self.ANDROID).items():
            for touch in re.finditer(r"\.(?:clickable|toggleable|selectable)\(", text):
                start = text.rindex("Modifier.", 0, touch.start())
                while text.endswith("else ", 0, start):
                    start = text.rindex("Modifier.", 0, start)
                size = re.findall(r"\.(?:size|height|heightIn)\(((?:[^()]|\([^()]*\))*)\)", text[start:touch.start()])
                sizes.setdefault(name.rsplit("/", 1)[1], []).append(min((int(n) for part in size for n in re.findall(r"(\d+)\.dp", part)), default=0))
        # The sign on the truck is a place of the drawing: CargoGameTableTest measures it.
        self.assertEqual({"CargoScreen.kt": [48], "CargoTruck.kt": [0], "GameChrome.kt": [48, 68, 64, 56]}, sizes)

    def test_every_button_under_the_table_has_a_word(self):
        for folder, suffix, word in ((self.ANDROID, ".kt", r"(?:\n\s*)?stringResource\(R\.string\.\w+\)"),
                                     (self.IPHONE, ".swift", r"(?:\n\s*)?label: GameText\.(?:plain|format)\(")):
            buttons = [(name, text[call.end():][:120]) for name, text in sources(folder, suffix=suffix).items()
                       for call in re.finditer(r"(?<!class )(?<!struct )\bGameActionItem\(", text)]
            self.assertGreater(len(buttons), 14)
            self.assertEqual([], [(name, text) for name, text in buttons if not re.match(word, text)])
        self.assertRegex(code(ROOT / self.ANDROID / "GameChrome.kt"), r"(?s)Icon\(action\.icon.{0,200}Text\(\s*action\.label,")
        self.assertRegex(code(ROOT / self.IPHONE / "GameChrome.swift"), r"AbIcon\(item\.icon[^\n]*\n\s*label\n")

    def test_a_button_that_is_off_has_an_outline_too(self):
        self.assertRegex(code(ROOT / self.ANDROID / "GameChrome.kt"), r"if \(action\.enabled\) Modifier else Modifier\.border\(1\.5\.dp")
        self.assertRegex(code(ROOT / self.IPHONE / "GameChrome.swift"), r"if !item\.enabled \{ shape\.strokeBorder\(")

    def test_a_mark_is_a_line_a_dot_or_a_number(self):
        drawn = re.compile(r"\b(?:drawPath|drawCircle|drawRoundRect|line|stroke|fill|strokeBorder|border|Text|FittedText|words\.draw)\(")
        for folder, suffix in ((self.ANDROID, ".kt"), (self.IPHONE, ".swift")):
            marks = [(name, text[:use.start()].rsplit("\n\n", 1)[-1][-260:]) for name, text in sources(folder, suffix=suffix).items()
                     for use in re.finditer(r"\bGameColors\.[Mm]ark\b", text)]
            self.assertGreater(len(marks), 8)
            self.assertEqual([], [(name, before) for name, before in marks if not drawn.search(before)])

    def test_only_carga_certa_has_a_clock_and_it_begins_calm(self):
        clock = re.compile(r"(?i)\b(?:ticks?|interval|deadline|countdown|timeleft)\b")
        rules = {**sources("domain/src/main/kotlin/com/anpfuel/domain/games"), **sources("iosApp/Sources/AnpFuelCore", suffix=".swift")}
        game = re.compile(r"/(Cargo|Checkers|Domino|Solitaire|Tiles)Game\w*\.(?:kt|swift)$")
        found = {(kind.group(1), name.rsplit(".", 1)[1]): bool(clock.search(text)) for name, text in sorted(rules.items()) if (kind := game.search(name))}
        self.assertEqual({(kind, suffix) for kind in ("Cargo", "Checkers", "Domino", "Solitaire", "Tiles") for suffix in ("kt", "swift")}, found.keys())
        timed = {game.search(name).group(1) for name, text in rules.items() if game.search(name) and clock.search(text)}
        self.assertEqual({"Cargo"}, timed)
        self.assertRegex(code(ROOT / self.ANDROID / "GamesStore.kt"), r"val pace: CargoPace = CargoPace\.CALM")


class SavedPlacesTest(unittest.TestCase):
    """B-BR-MAP25-06: the saved places open without the location, with large actions, and only a plan opens as a plan."""

    UI = ROOT / "app/src/main/kotlin/com/anpfuel/app"

    def test_the_map_opens_them_whatever_the_phone_allows(self):
        controls = code(self.UI / "ui/map/MapControlsCard.kt")
        self.assertRegex(controls, r'(?s)if \(onOpenSaved != null\) \{\s*OutlinedButton\(\s*onClick = onOpenSaved,.{0,260}testTag\("map-open-saved"\)')
        self.assertNotRegex(controls, r"(?i)permission|denied|granted")
        self.assertRegex(code(self.UI / "ui/map/MapScreen.kt"), r"\n\s*onOpenSaved = onOpenSaved,")
        graph = code(self.UI / "navigation/AnpNavGraph.kt")
        self.assertRegex(graph, r"\n\s*onOpenSaved = \{ navController\.navigate\(Routes\.MAP_SAVED\)")
        # The page itself asks for the location only to record a trip.
        page = code(self.UI / "ui/map/SavedScreen.kt")
        self.assertEqual(1, page.count("permissions.launch("))
        self.assertRegex(page, r'(?s)permissions\.launch\(.{0,500}testTag\("saved-record-start"\)')

    def test_every_action_of_the_list_has_48_dp(self):
        page = code(self.UI / "ui/map/SavedScreen.kt")
        rows = page[page.index("LazyColumn("):page.index('testTag("saved-back")') + 40]
        self.assertIn("items(ui.trips", rows)
        buttons = re.split(r"(?<!\w)(?:Outlined|Text)?Button\(", rows)[1:]
        self.assertGreater(len(buttons), 10)
        self.assertEqual([], [text[:80] for text in buttons if "heightIn(min = 48.dp)" not in text.split("Text(")[0]])
        self.assertGreater(rows.count("FlowRow("), 3)

    def test_only_a_route_plan_offers_to_open(self):
        page = code(self.UI / "ui/map/SavedScreen.kt")
        self.assertEqual(1, page.count("onOpenTrip(trip.id)"))
        self.assertRegex(page, r"(?s)if \(trip\.kind == SavedTripKind\.ROUTE_PLAN\) \{\s*TextButton\(\s*onClick = \{ onOpenTrip\(trip\.id\) \}")
        self.assertRegex(code(ROOT / "iosApp/Sources/AnpFuelShell/NavigationCoordinator.swift"),
                         r"init\?\(plan: SavedMapTrip\) \{\s*guard plan\.kind == \.routePlan,")


class AppleExitTest(unittest.TestCase):
    """B-BR-STORE-09 on the iPhone: who deletes the account reads that the store keeps charging, and where to stop it."""

    SHELL = "iosApp/Sources/AnpFuelShell"

    def test_the_only_deletion_of_the_account_shows_the_warning_first(self):
        texts = sources(self.SHELL, suffix=".swift")
        callers = [name for name, text in texts.items() if re.search(r"(?<!func )\bdeleteAccountAndPurge\(\)", text)]
        self.assertEqual([f"{self.SHELL}/ProfileTabViews.swift"], callers)
        text = texts[callers[0]]
        notes = re.search(r"private var deletionNotes: \[String\] \{\n(.*?)\n    \}\n", text, re.S)[1]
        self.assertEqual('return notes + [String(localized: "premium.delete_warning")]', notes.splitlines()[-1].strip())
        self.assertEqual(1, notes.count("return"))
        alert = re.search(r'\.alert\(String\(localized: "android\.auth_delete_title"\), isPresented: \$confirmDelete\) \{(.*?)\n            \}\n', text, re.S)[1]
        self.assertEqual(1, alert.count("deleteAccountAndPurge()"))
        self.assertEqual(1, text.count("deleteAccountAndPurge()"))
        self.assertIn("message: {\n                Text(deletionNotes.joined(", alert)

    def test_the_warning_is_written_in_every_language_of_the_iphone(self):
        strings = json.loads((ROOT / self.SHELL / "Localizable.xcstrings").read_text(encoding="utf-8"))["strings"]
        languages = set(strings["android.auth_delete_title"]["localizations"])
        warning = {language: entry["stringUnit"]["value"] for language, entry in strings["premium.delete_warning"]["localizations"].items()}
        self.assertEqual(languages, set(warning))
        self.assertEqual(len(warning), len({value for value in warning.values() if value.strip()}))
        for language, words in {"en": ("will not stop billing", "Cancel", "store"), "pt-BR": ("não encerra a cobrança", "Cancele", "loja")}.items():
            for word in words:
                self.assertIn(word, warning[language])

    def test_the_subscription_is_managed_on_the_page_of_apple(self):
        texts = sources(self.SHELL, suffix=".swift")
        sheets = {name: text for name, text in texts.items() if "manageSubscriptionsSheet" in text}
        self.assertEqual([f"{self.SHELL}/PremiumPageViews.swift"], list(sheets))
        page = sheets[f"{self.SHELL}/PremiumPageViews.swift"]
        self.assertEqual(["$model.showManageSheet"], re.findall(r"\.manageSubscriptionsSheet\(isPresented: (.*?)\)", page))
        self.assertEqual(1, page.count("model.showManageSheet = true"))
        other = re.compile(r"play\.google\.com/store/account|billing\.stripe|customer.?portal", re.I)
        self.assertEqual({}, {name: found for name, text in texts.items() if (found := other.findall(text))})


class PortalFrameTest(unittest.TestCase):
    """B-BR-PORTAL-01: the four signed-in portals take the frame from one place and add only what their pages need."""

    SHELL = "landing/scripts/portal/shell.mjs"
    PORTALS = {"admin-web": "admin-web/scripts/build.mjs", "business-web": "business-web/scripts/build.mjs",
               "developer-web": "developer-web/scripts/build.mjs", "chat-web": "chat-web/build.mjs"}
    FRAME = r"portal-(?:bar|menu|brand|search|field|found|sr|session|nav|group|icon|count|tabs|chip)"
    # A page may place a piece of the frame, or undo the site styles around it. The list only gets shorter.
    ADJUSTED = {
        "admin-web": {"portal-tabs", "portal-nav", "portal-chip"},
        "business-web": {"portal-chip", "portal-count", "portal-icon"},
        "developer-web": {"portal-nav", "portal-bar"},
        "chat-web": set(),
    }

    def files(self, portal, *suffixes):
        """The sources of a portal by name, without its tests, its packages and what it built."""
        found = {}
        for folder, folders, names in os.walk(ROOT / portal):
            folders[:] = sorted(set(folders) - {"tests", "node_modules", "dist"})
            found.update({os.path.relpath(os.path.join(folder, name), ROOT): pathlib.Path(folder, name).read_text(encoding="utf-8")
                          for name in sorted(names) if name.endswith(suffixes)})
        self.assertTrue(found, portal)
        return found

    def test_every_build_writes_the_shared_files_as_they_are(self):
        for portal, build in self.PORTALS.items():
            with self.subTest(portal):
                text = code(ROOT / build)
                taken = re.search(r"import \{([^}]*)\} from '([^']*/portal/shell\.mjs)'", text)
                self.assertTrue(taken, "the build does not import the shared frame")
                self.assertEqual(ROOT / self.SHELL, (ROOT / build).parent.joinpath(taken[2]).resolve())
                self.assertLessEqual({"PORTAL_FILES", "portalFile"}, set(re.findall(r"\w+", taken[1])))
                whole = (r"for\s*\(const (\w+) of PORTAL_FILES\)\s*\w+\(\1,\s*portalFile\(\1\)\);"
                         r"|PORTAL_FILES\.map\(\((\w+)\) => \{\s*const content = portalFile\(\2\);(?:(?!content =).)*?writeFileSync\([^;]*, content\);")
                self.assertEqual(1, len(re.findall(whole, text, re.S)))
                self.assertEqual(1, len(re.findall(r"portalFile\(", text)))

    def test_every_portal_draws_the_strip_and_the_menu_with_the_shared_functions(self):
        for portal in self.PORTALS:
            with self.subTest(portal):
                texts = self.files(portal, ".mjs")
                for function in ("portalBar", "portalNav"):
                    users = [name for name, text in texts.items() if f"{function}({{" in text]
                    self.assertEqual(1, len(users), (function, users))
                    self.assertRegex(texts[users[0]], rf"import \{{[^}}]*\b{function}\b[^}}]*\}} from '[^']*/landing/scripts/portal/shell\.mjs'")

    def test_no_portal_keeps_a_copy_of_the_frame(self):
        for portal in self.PORTALS:
            with self.subTest(portal):
                files = self.files(portal, ".html", ".mjs", ".js", ".ts", ".css")
                self.assertEqual([], [name for name in files if os.path.basename(name) in {"portal.css", "portal.js", "shell.mjs"}])
                frame = re.compile(r"class=\"portal-(?:bar|nav|search|menu|brand)\"|id=\"portal-(?:query|results)\"")
                self.assertEqual([], [name for name, text in files.items() if frame.search(text)])

    def test_a_portal_adds_only_the_styles_of_its_pages(self):
        shared = (ROOT / "landing/scripts/portal/portal.css").read_text(encoding="utf-8")
        for name in ("bar", "nav", "search", "tabs"):
            self.assertIn(f".portal-{name}", shared)
        for portal, allowed in self.ADJUSTED.items():
            with self.subTest(portal):
                css = re.sub(r"/\*.*?\*/", "", "".join(self.files(portal, ".css").values()), flags=re.S)
                used = set(re.findall(rf"\.({self.FRAME})\b(?!-)", css))
                self.assertEqual(allowed, used)
                # None of them is a rule for the piece alone: each one names the page around it.
                alone = [selector for rule in re.findall(r"([^{}]+)\{", css) for selector in rule.split(",")
                         if re.fullmatch(rf"\.{self.FRAME}(?:[:\[][^ ]*)?", selector.strip())]
                self.assertEqual([], alone)



class EvExistingAccountingTest(unittest.TestCase):
    """B-BR-MAP28-06: the EV journey writes no new money or restriction gate."""

    def test_ev_journey_reuses_existing_accounting_without_new_restrictions(self):
        files = {
            "app/src/main/kotlin/com/anpfuel/app/ui/map/EvTripSection.kt": code(ROOT / "app/src/main/kotlin/com/anpfuel/app/ui/map/EvTripSection.kt"),
            "app/src/main/kotlin/com/anpfuel/app/ui/map/EvTripViewModel.kt": code(ROOT / "app/src/main/kotlin/com/anpfuel/app/ui/map/EvTripViewModel.kt"),
            "application/src/main/kotlin/com/anpfuel/application/usecase/ev/PlanEvTripUseCase.kt": code(ROOT / "application/src/main/kotlin/com/anpfuel/application/usecase/ev/PlanEvTripUseCase.kt"),
        }
        forbidden = re.compile(r"\b(?:Premium|Entitlement|Entitlements|Subscription|Checkout|Billing|Payment|Paywall|Coins|PrivacyGate)\w*\b")
        for name, text in files.items():
            self.assertIsNone(forbidden.search(text), name)
        self.assertIn("HomeChargingAction(", files["app/src/main/kotlin/com/anpfuel/app/ui/map/EvTripSection.kt"])
        self.assertIn("EvChargingPlanRules", files["application/src/main/kotlin/com/anpfuel/application/usecase/ev/PlanEvTripUseCase.kt"])

if __name__ == "__main__":
    unittest.main()
