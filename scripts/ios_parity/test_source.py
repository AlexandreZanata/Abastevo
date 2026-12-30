"""What the fingerprint must notice, and what it must stay quiet about (B-BR-PARITY-05)."""
import unittest

import source

BASE = '''
package com.anpfuel.app.ui.home
import androidx.compose.material3.Text

/** Old comment. */
@Composable
fun HomeCard(prices: List<Price>, onOpen: () -> Unit) {
    val shown = prices.filter { it.age <= 7 }
    if (shown.isEmpty()) {
        Text(stringResource(R.string.home_empty))
    } else {
        SavingsRow(shown.first(), Modifier.padding(16.dp))
        Button(onClick = onOpen) { Text(stringResource(R.string.home_open)) }
    }
}
'''


def change(before, after):
    return source.difference({"Home.kt": before}, {"Home.kt": after})


class Quiet(unittest.TestCase):
    def quiet(self, after, before=BASE):
        self.assertEqual([], change(before, after))

    def test_comments_imports_and_layout_of_the_code(self):
        self.quiet(BASE.replace("Old comment", "A new 42 \"comment\"").replace("import androidx", "import kotlin.math.max\nimport androidx")
                   .replace("    } else {\n", "    }\n\n    else\n    {\n        // 99\n"))

    def test_new_names_for_own_functions_values_and_parameters(self):
        self.quiet(BASE.replace("HomeCard", "ExploreCard").replace("shown", "visible").replace("onOpen", "onOpenCity"))

    def test_a_part_moved_to_its_own_function(self):
        self.quiet(BASE.replace("        Button(onClick = onOpen) { Text(stringResource(R.string.home_open)) }\n", "        OpenButton(onOpen)\n")
                   + "\n@Composable\nprivate fun OpenButton(onOpen: () -> Unit) {\n    Button(onClick = onOpen) { Text(stringResource(R.string.home_open)) }\n}\n")

    def test_test_tags_logs_previews_and_messages_for_developers(self):
        self.quiet(BASE.replace("Modifier.padding(16.dp)", 'Modifier.testTag("savings").padding(16.dp)')
                   .replace("    val shown", '    Log.d("home", "drawn 3 times")\n    require(prices.size >= 0) { "never 12" }\n    val shown')
                   + '\n@Preview(widthDp = 320)\n@Composable\nprivate fun HomeCardPreview() {\n    HomeCard(sample(5)) {}\n    Text("Preview 77")\n}\n',
                   BASE.replace("    val shown", "    require(prices.size >= 0)\n    val shown"))

    def test_a_named_constant_for_the_same_number(self):
        self.quiet("private const val MAX_AGE_DAYS = 7\n" + BASE.replace("<= 7", "<= MAX_AGE_DAYS"))

    def test_generic_types_are_not_comparisons(self):
        self.quiet(BASE.replace("List<Price>", "Map<String, List<Price>>"))


class Noticed(unittest.TestCase):
    def noticed(self, after, *facts, before=BASE):
        found = change(before, after)
        for fact in facts:
            self.assertIn(fact, found)

    def test_text_number_comparison_and_branch(self):
        self.noticed(BASE.replace("home_empty", "home_none"), "- text home_empty", "+ text home_none")
        self.noticed(BASE.replace("<= 7", "<= 14"), "- value 7", "+ value 14")
        self.noticed(BASE.replace("<= 7", "< 7"), "- rule <=", "+ rule <")
        self.noticed(BASE.replace("shown.isEmpty()", "!shown.isEmpty()"), "+ rule !")
        self.noticed(BASE.replace("16.dp", "24.dp"), "- value 16.dp", "+ value 24.dp")

    def test_an_action_or_a_block_removed(self):
        self.noticed(BASE.replace("        SavingsRow(shown.first(), Modifier.padding(16.dp))\n", ""), "- call SavingsRow")

    def test_blocks_in_another_order(self):
        row = "        SavingsRow(shown.first(), Modifier.padding(16.dp))\n"
        button = "        Button(onClick = onOpen) { Text(stringResource(R.string.home_open)) }\n"
        self.assertEqual(["~ order in HomeCard"], change(BASE, BASE.replace(row + button, button + row)))

    def test_a_format_call_without_any_number(self):
        before = "fun show(v: BigDecimal) = v.toPlainString()\n"
        self.noticed("fun show(v: BigDecimal) = v.stripTrailingZeros().toPlainString()\n", "+ call stripTrailingZeros", before=before)

    def test_requests_and_enum_entries(self):
        self.noticed(BASE + '\nenum class Source { ANP, COMMUNITY }\nval path = "/v1/prices"\n', "+ constant COMMUNITY", '+ literal "/v1/prices"')

    def test_swift_texts_and_values(self):
        before = 'struct A: View { var body: some View { Text(String(localized: "android.home_open")).padding(16) } }\n'
        self.assertEqual(["+ value 20", "- value 16"], source.difference({"A.swift": before}, {"A.swift": before.replace("16", "20")}))
        self.assertIn("+ text android.home_title", source.difference({"A.swift": before}, {"A.swift": before.replace("home_open", "home_title")}))
        game = 'struct A: View { var body: some View { Text(GameText.format("android.games_best", GameText.number(best))) } }\n'
        self.assertEqual(["+ text android.games_wins", "- text android.games_best"],
                         sorted(source.difference({"A.swift": game}, {"A.swift": game.replace("games_best", "games_wins")})))


if __name__ == "__main__":
    unittest.main()
