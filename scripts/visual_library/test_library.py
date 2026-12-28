"""B-BR-VISUAL-01. Offline contract, including failures before registration."""
import unittest

from catalog import reconcile, read, write
from discover import discover, Key


def components(path, source):
    return {key.name: sample.code for key, sample in discover(path, source)}


class Detection(unittest.TestCase):
    def test_chat_portal_sources(self):
        self.assertIn(".budget", components("chat-web/src/app.css", ".budget { display: grid; }"))
        self.assertIn("#permit", components("chat-web/src/index.html", '<input id="permit">'))
        self.assertFalse(components("chat-web/dist/index.html", '<input id="permit">'))

    def test_kotlin(self):
        rows = components("maps/engine/src/main/kotlin/Map.kt", '''
            // @Composable fun Comment() {}
            val text = "@Composable fun Quote() {}"
            fun other(slot: @Composable () -> Unit) {}
            @Composable
            @Suppress("Test")
            private fun <T> RowScope.Pin(
                value: T, content: @Composable (T) -> Unit = {},
            ) { Text("}"); content(value) }
            @androidx.compose.runtime.Composable fun Chip() = Text("name")
            val icon: @Composable () -> Unit = { Icon() }
            val label: TextStyle
                @Composable get() = MaterialTheme.typography.labelSmall
            class Map(context: Context) : View(context) { override fun onDraw(c: Canvas) {} }
        ''')
        self.assertEqual(set(rows), {"RowScope.Pin", "Chip", "icon", "label", "Map"})
        self.assertIn("content(value)", rows["RowScope.Pin"])
        self.assertNotIn("fun Chip", rows["RowScope.Pin"])
        self.assertIn('Text("name")', rows["Chip"])

    def test_same_name_in_distinct_kotlin_types(self):
        rows = components("app/src/main/ui/Banners.kt", """
            data class Model(val name: String)
            data object Unavailable : State
            object Offer {
                @Composable fun Dash() { Text("offer") }
                @Composable fun Dash(text: String) { Text(text) }
            }
            class Account(val member: Boolean) {
                @Composable fun Dash() { Text("account") }
            }
            @Composable fun Dash() { Text("root") }
        """)
        self.assertEqual(set(rows), {"Offer.Dash", "Account.Dash", "Dash"})
        self.assertIn("Text(text)", rows["Offer.Dash"])
        self.assertNotIn("account", rows["Offer.Dash"])

    def test_quoted_constants_are_not_slots_or_scopes(self):
        rows = components("app/src/main/theme/Style.kt", """
            const val PROFILE_TEST_TAG = "profile"
            @Composable
            fun Header() {}
            val label = "hi"
            val accent = Color.Blue
            @get:Composable val Style.ink get() = MaterialTheme.colorScheme.primary
        """)
        self.assertEqual(set(rows), {"PROFILE_TEST_TAG", "Header", "label", "accent", "Style.ink"})
        self.assertEqual(rows["label"], 'val label = "hi"')
        self.assertNotIn("Composable", rows["PROFILE_TEST_TAG"])
        self.assertIn("primary", rows["Style.ink"])

    def test_product_directory_endings(self):
        for folder in ("latest", "contest", "contests"):
            self.assertIn("Dash", components(f"app/src/main/{folder}/UI.kt", "@Composable fun Dash() {}"))
            self.assertIn("badge", components(f"landing/src/{folder}/UI.js", "function badge() { return '<i/>'; }"))
        for path in ("app/src/enterpriseDeviceTest/Fake.kt", "iosApp/AnpFuelUITests/Example.swift"):
            self.assertFalse(components(path, "struct Foo: View {}" if path.endswith(".swift") else "@Composable fun Foo() {}"))

    def test_dom_creation_and_jsx_components(self):
        rows = components("landing/src/pins.tsx", """
           export function Badge() { return <Pin/>; }
           const Panel = () => <ui.Card variant="compact"/>;
           const star = document.createElement('span');
           const text = 'document.createElement()';
           const data = Box<Model>();
        """)
        self.assertEqual(set(rows), {"Badge", "Panel", "star"})
        self.assertIn("createElement", rows["star"])

    def test_android_resources(self):
        self.assertIn("map", components("app/src/ads/res/layout-land/map.xml", "<View/>"))
        rows = components("app/src/main/res/values/night.xml", '''
            <resources><style name="Brand.Dark"/><color name="accent">#000</color>
            <string name="skip">label</string></resources>
        ''')
        self.assertEqual(set(rows), {"Brand.Dark", "accent"})
        self.assertIn("Ink", components("app/src/main/ui/theme/Color.kt", "val Ink = Color.Black"))

    def test_swift(self):
        rows = components("iosApp/Sources/App/Sheet.swift", '''
            /* struct Disabled: View {} */
            struct Sheet<Item: View>: Identifiable, SwiftUI.View {
                var body: some View { Text("}") }
                private var badge: some View { Dot() }
                @ViewBuilder func cell(_ i: Item) -> some View { i }
                struct Dot: Shape { }
            }
            struct Model<T: View> { }
            extension Map: UIViewRepresentable {}
            struct Brand: ButtonStyle {}
        ''')
        self.assertEqual(set(rows), {"Sheet", "Sheet.badge", "Sheet.cell", "Sheet.Dot", "Map", "Brand"})
        self.assertIn("Dot()", rows["Sheet.badge"])
        self.assertNotIn("struct Model", rows["Sheet"])

    def test_browser_surfaces(self):
        for site in ("business-web", "admin-web", "developer-web", "landing"):
            rows = components(site + "/src/cards.ts", '''
                // function Bad() { document.createElement("div") }
                export function mountCards(doc: Document) {
                    function badge() { return doc.createElement("div"); }
                }
                class ConsoleView {
                    renderRows() { this.root.replaceChildren(); }
                }
                const tag = (label) => `<small>` + label + `</small>`;
                function data() { /* <div> */ return el<HTMLDivElement>(); }
                const ICONS = {
                  brand: "M12 30 Z",
                };
                function typed(): { reset(): void } { return document.createElement("b"); }
            ''')
            self.assertTrue({"mountCards", "mountCards.badge", "ConsoleView",
                             "ConsoleView.renderRows", "tag"} <= set(rows), rows)
            self.assertNotIn("Bad", rows)
            self.assertNotIn("data", rows)
            self.assertIn("<small>", rows["tag"])
            self.assertIn("ICONS.brand", rows)
            self.assertIn("createElement", rows["typed"])

    def test_nested_browser_templates(self):
        source = """
        const price = `<ul>
            ${items.map(item => `<li>${item.name}</li>`).join('')}
        </ul>`;
        const separate = 1;
        """
        example = components("landing/scripts/content/x.mjs", source)["price"]
        self.assertTrue(example.endswith("</ul>`;"), example)
        self.assertNotIn("separate", example)

    def test_style_and_markup(self):
        rows = components("landing/static/a.css", '''
            /* .wrong {} */
            :root { --accent: #fff }
            @media (width < 20rem) { .chip, .price:hover { color: var(--accent); } }
            .chip { display: flex }
        ''')
        self.assertIn("--accent", rows)
        self.assertIn(".price:hover", rows)
        self.assertIn("display: flex", rows[".chip"])
        self.assertIn("var(--accent)", rows[".chip"])
        self.assertNotIn(".wrong", rows)
        page = components("admin-web/static/index.html", '''
            <!-- <aside id="skip"></aside> -->
            <main><section id="orders"><div>Cards</div></section></main>
        ''')
        self.assertIn("Cards", page["#orders"])
        self.assertNotIn("#skip", page)

    def test_go_templates_balance_nested_controls(self):
        rows = components("backend/internal/modules/enterpriseexport/portalgen/a.go", '''
            // {{define "bogus"}}{{end}}
            const page = `{{define "card"}}{{if .Show}}<b/>{{end}}<span/>{{end}}
            {{- define "pill" -}}<p/>{{end}}`
        ''')
        self.assertEqual(set(rows), {"card", "pill"})
        self.assertIn("<span/>", rows["card"])
        self.assertNotIn("pill", rows["card"])

    def test_non_product(self):
        for path in ("app/src/androidTest/Example.kt", "iosApp/Tests/Mock.swift",
                     "business-web/tests/fixture.ts", "landing/dist/old.html",
                     "landing/node_modules/demo.ts"):
            self.assertFalse(components(path, "@Composable fun Foo() {}"), path)


class Ledger(unittest.TestCase):
    first = Key("app/src/main/Pin.kt", "compose", "Pin")
    second = Key("app/src/main/Pin.kt", "compose", "Banner")

    def test_omission_and_unapproved_rename(self):
        a = reconcile([], {self.first})
        with self.assertRaisesRegex(ValueError, "missing"):
            reconcile(a, {self.first, self.second}, check=True)
        with self.assertRaisesRegex(ValueError, "removed"):
            reconcile(a, {self.second})
        self.assertEqual(a, reconcile(a, {self.first}, check=True))

    def test_explicit_move_and_retirement_are_permanent(self):
        a = reconcile([], {self.first})
        b = reconcile(a, {self.second}, moves={"AV-000001": self.second})
        self.assertEqual(b[-1].serial, a[0].serial)
        c = reconcile(b, set(), retire={"AV-000001"})
        d = reconcile(c, {self.first})
        self.assertEqual(d[-1].serial, "AV-000002")
        self.assertEqual(read(write(d), previous=write(c)), d)
        for broken in (write(d).replace("000002", "000001"), write(d).replace("000002", "000003"),
                       write(d).replace("Pin", "New"), write(a)):
            with self.assertRaises(ValueError):
                read(broken, previous=write(c))

    def test_no_duplicate_or_conflicting_identity(self):
        a = reconcile([], {self.first, self.second})
        with self.assertRaises(ValueError):
            reconcile(a, {self.second}, moves={"AV-000002": self.second})
        with self.assertRaises(ValueError):
            reconcile(a, {self.second}, retire={"AV-000001"})
        with self.assertRaises(ValueError):
            read(write(a) + write(a).splitlines(keepends=True)[-1])


class CurrentSources(unittest.TestCase):
    """Independent probes against the shipping source trees. No cached examples required."""

    @classmethod
    def setUpClass(cls):
        from pathlib import Path
        from catalog import active

        cls.root = Path(__file__).resolve().parents[2]
        cls.lookup = active(read((cls.root / "docs/visual-library/catalog.tsv").read_text()))

    def test_register_is_usable_on_each_surface(self):
        for platform, kind, name, fragment in [
            ("android", "compose", "FuelPriceCard", "@Composable"),
            ("android", "compose", "MapHost", "MapHostContent("),
            ("ios", "swiftui", "EnergiaCard", "var body: some View"),
            ("business-web", "renderer", "controls", "createElement("),
            ("admin-web", "renderer", "bindAccounts", "renderResults("),
            ("developer-web", "renderer", "layout", "<html"),
            ("landing", "renderer", "portalBar", "</header>"),
            ("portal", "template", "station", '{{template "foot" .}}'),
        ]:
            with self.subTest(platform=platform, name=name):
                key, = [k for k in self.lookup.values() if (k.platform, k.kind, k.name) == (platform, kind, name)]
                source = (self.root / key.path).read_text(encoding="utf-8")
                sample = dict(discover(key.path, source))[key]
                self.assertIn(fragment, sample.code)
                self.assertIn(source.splitlines()[sample.line - 1].strip().split()[-1], sample.code)

    def test_every_static_page_and_go_template(self):
        import re

        for root in ("landing/static", "landing/prototype", "admin-web/static", "business-web/static", "developer-web/static"):
            paths = {str(source.relative_to(self.root)) for source in (self.root / root).rglob("*.html")}
            self.assertEqual(paths, {k.path for k in self.lookup.values()
                                     if k.kind == "page" and k.path.startswith(root + "/")})
        directory = self.root / "backend/internal/modules/enterpriseexport/portalgen"
        templates = {(str(p.relative_to(self.root)), name) for p in directory.glob("*.go")
                     if not p.name.endswith("_test.go") for name in re.findall(
                         r'{{-?\s*(?:define|block)\s+"([^"]+)"', p.read_text()
                     )}
        self.assertTrue(templates)
        self.assertEqual(templates, {(k.path, k.name) for k in self.lookup.values()
                                     if k.kind == "template" and k.path.endswith(".go") and "/portalgen/" in k.path})

    def test_all_map_assets_and_atlas_symbols(self):
        import xml.etree.ElementTree as ET

        folder = self.root / "app/src/main/assets/symbols"
        paths = {str(f.relative_to(self.root)) for f in folder.rglob("*") if f.is_file()}
        indexed = {key.path for key in self.lookup.values()}
        self.assertFalse(paths - indexed)
        atlas = {node.attrib["name"] for f in folder.rglob("*.sdf") for node in ET.parse(f).iter("symbol")}
        self.assertTrue(atlas)
        self.assertEqual(atlas, {key.name for key in self.lookup.values() if key.kind == "symbol"})
