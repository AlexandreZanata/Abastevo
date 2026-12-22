package com.anpfuel.app.navigation

import android.content.res.Configuration
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.ui.theme.AnpFuelTheme
import java.util.Locale
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Tab names are never cut, whatever the language, the phone width or the text size. */
@RunWith(AndroidJUnit4::class)
class BottomBarLabelsTest {
    @get:Rule val compose = createComposeRule()

    private data class Case(val language: String, val width: Int, val fontScale: Float)

    @Test
    fun everyTabNameFitsInOneLine() {
        val base = InstrumentationRegistry.getInstrumentation().targetContext
        val cases = listOf("pt-BR", "en", "es", "de", "fr", "ru", "ja", "zh-CN").flatMap { language ->
            listOf(320, 360).flatMap { width -> listOf(1f, 1.3f, 2f).map { Case(language, width, it) } }
        }
        var case by mutableStateOf(cases.first())
        fun localized(language: String) = Configuration(base.resources.configuration)
            .apply { setLocale(Locale.forLanguageTag(language)) }
        compose.setContent {
            val configuration = localized(case.language)
            CompositionLocalProvider(
                LocalConfiguration provides configuration,
                LocalContext provides base.createConfigurationContext(configuration),
                LocalDensity provides Density(LocalDensity.current.density, case.fontScale),
            ) {
                AnpFuelTheme(darkTheme = false, dynamicColor = false) {
                    AbastevoBottomBar(Routes.COMMUNITY, {}, Modifier.width(case.width.dp))
                }
            }
        }
        val cut = mutableListOf<String>()
        for (next in cases) {
            case = next
            compose.waitForIdle()
            val resources = base.createConfigurationContext(localized(next.language)).resources
            for (tab in NavigationTab.entries) {
                val name = resources.getString(tab.titleRes)
                val layouts = mutableListOf<TextLayoutResult>()
                compose.onNodeWithText(name, useUnmergedTree = true)
                    .performSemanticsAction(SemanticsActions.GetTextLayoutResult) { it(layouts) }
                assertTrue(layouts.isNotEmpty())
                val layout = layouts.single()
                if (layout.multiParagraph.maxIntrinsicWidth > layout.size.width || layout.getLineEnd(0) < name.length) {
                    cut += "$name $next"
                }
            }
        }
        assertFalse(cut.joinToString("\n"), cut.isNotEmpty())
    }
}
