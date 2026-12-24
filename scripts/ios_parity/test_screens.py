"""Order, states and design values of the screens (B-BR-PARITY-07 and 08), on small sources."""
import unittest

import look
import screens

KOTLIN = {"app/a/HomeScreen.kt": '''
@Composable fun HomeScreen(state: S) {
    if (state.loading) CircularProgressIndicator()
    if (state.failed) Text(stringResource(R.string.failed)) else Header(state)
    Footer()
}
@Composable private fun Header(state: S) { Text(stringResource(R.string.title)); Chips { Text(stringResource(R.string.chip)) } }
''', "app/a/Footer.kt": '@Composable fun Footer() { Button(onClick = {}) { Text(stringResource(R.string.open)) } }',
          "app/b/Footer.kt": '@Composable fun Footer() { Text(stringResource(R.string.other)) }'}
SWIFT = {"HomeView": '''
struct HomeView: View {
    var body: some View {
        if model.loading { ProgressView().padding() }
        if model.failed { Text(String(localized: "android.failed")) } else { header }
        FooterView()
    }
    private var header: some View { VStack { Text(String(localized: "android.title")); chip(1) } }
    private func chip(_ n: Int) -> some View { Text(String(localized: "android.chip")) }
}
struct FooterView: View { var body: some View { Button(String(localized: "android.open")) {} } }
struct OtherView: View { var body: some View { Text(String(localized: "android.other")) } }
'''}
TEXTS = ["failed", "title", "chip", "open"]


class Order(unittest.TestCase):
    def test_reads_each_screen_from_top_to_bottom(self):
        self.assertEqual(TEXTS, screens.Kotlin(KOTLIN).screen("Home", "app/a/HomeScreen.kt")[0])
        self.assertEqual(TEXTS, screens.Swift(SWIFT).screen("HomeView")[0])

    def test_finds_the_view_of_a_screen(self):
        self.assertEqual({"view": "HomeView", "texts": TEXTS}, screens.pair(TEXTS, screens.Swift(SWIFT), ["HomeView"]))

    def test_the_same_change_on_both_sides_passes(self):
        self.assertIsNone(screens.moved(TEXTS, ["title", "failed", "chip", "open"], ["title", "failed", "chip", "open"]))

    def test_a_section_that_moved_on_one_side(self):
        self.assertEqual(("open", "failed"), screens.moved(TEXTS, ["open", "failed", "title", "chip"], TEXTS))

    def test_new_and_removed_texts_do_not_count(self):
        self.assertIsNone(screens.moved(TEXTS, ["title", "new", "failed", "chip"], ["title", "failed", "old", "open"]))


class States(unittest.TestCase):
    def test_what_a_screen_draws_and_not_what_nothing_calls(self):
        android = {**KOTLIN, "app/a/Dead.kt": "@Composable fun Dead() { Slider(1) }"}
        _, parts = screens.Kotlin(android).screen("Home", "app/a/HomeScreen.kt")
        self.assertEqual({"loading"}, screens.kinds(screens.words(parts), screens.ANDROID_KINDS))
        _, parts = screens.Swift(SWIFT).screen("HomeView")
        self.assertEqual({"loading"}, screens.kinds(screens.words(parts), screens.IOS_KINDS))

    def test_the_same_kind_has_other_names(self):
        self.assertEqual({"pull to refresh", "dialog", "switch"},
                         screens.kinds(["PullToRefreshBox", "AlertDialog", "Switch"], screens.ANDROID_KINDS))
        self.assertEqual({"pull to refresh", "dialog", "switch"},
                         screens.kinds(["refreshable", "confirmationDialog", "Toggle"], screens.IOS_KINDS))


class Look(unittest.TestCase):
    ANDROID = '''
    val Mist = Color(0xFFF3F3F0)
    object Dark { val Background = Mist
        val Error = Color(0xFFF2B8B5) }
    object Light { val Error = Color(0xFFB3261E) }
    object Tint { fun of(p: P) = when (p) { P.ETHANOL -> if (dark) Dark.Error else Mist } }
    val gap = 16.dp
    val small = RoundedCornerShape(12.dp)
    val title = display(FontWeight.Bold, size = 20, lineHeight = 28)
    val text = body(size = 17, lineHeight = 26)
    '''
    IOS = '''
    static let mist = Color(red: 0.953, green: 0.953, blue: 0.941)
    static let errorRed = Color(hex: 0xB3261E)
    static func error(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0xF2B8B5) : errorRed }
    var tint: UInt32 { switch self { case .ethanol: return 0xF2B8B5
        case .cng: return 0x00838F } }
    static let title = manrope("Bold", 20, .title3)
    static let text = sourceSans(17, .body)
    var radius: CGFloat = 12
    '''

    def test_values_of_both_languages_are_comparable(self):
        for android, ios in (("Mist", "mist"), ("Dark.Background", "mist"), ("Dark.Error", "error dark"), ("Light.Error", "error light"),
                             ("Light.Error", "errorRed"), ("Tint.ETHANOL dark", "tint.ethanol"), ("Tint.ETHANOL light", "mist"),
                             ("title", "title"), ("text", "text"), ("small", "radius")):
            self.assertIsNotNone(look.value(self.ANDROID, android), android)
            self.assertTrue(look.equal(look.value(self.ANDROID, android), look.value(self.IOS, ios)), (android, ios))

    def test_a_different_value(self):
        self.assertFalse(look.equal(look.value(self.ANDROID, "Mist"), look.value(self.IOS, "errorRed")))
        self.assertFalse(look.equal(look.value(self.ANDROID, "gap"), look.value(self.IOS, "radius")))

    def test_an_unknown_name(self):
        self.assertIsNone(look.value(self.IOS, "gone"))


if __name__ == "__main__":
    unittest.main()
