package com.anpfuel.app.ui.home

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.typeWithoutKeyboard
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class HomeEconomyTest {
    @get:Rule val compose = createComposeRule()

    private fun show(scale: Float) {
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, scale)) {
                AnpFuelTheme(darkTheme = false, dynamicColor = false) {
                    Box(Modifier.width(288.dp)) {
                        HomeSavingsCard(
                            HomeSavingsUiModel(
                                FuelProduct.GASOLINE_REGULAR, 50, "R$ 9,00", "R$ 6,59", "R$ 6,77", "13–19 dez. 2026",
                                lowestInput = "6,59", averageInput = "6,77",
                            ), {}, {},
                        )
                    }
                }
            }
        }
    }

    @Test fun compactCardAndLiveRecalculation() {
        show(1f)
        val card = compose.onNodeWithTag("home_savings")
        card.assertIsDisplayed()
        val bounds = card.getUnclippedBoundsInRoot()
        assertTrue(bounds.bottom - bounds.top < 205.dp)
        compose.onNodeWithTag("home_simulate").performClick()
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        fun input(id: Int, text: String) = compose.onNodeWithTag("detour_" + context.getString(id))
            .performScrollTo().typeWithoutKeyboard(text)
        input(R.string.detour_consumption, "10")
        input(R.string.detour_distance, "8")
        compose.onNodeWithTag("detour_result").assertTextContains("3,73", substring = true)
        input(R.string.detour_volume, "20")
        compose.onNodeWithTag("detour_result").assertTextContains("1,67", substring = true)
        input(R.string.detour_consumption, "0")
        compose.onNodeWithTag("detour_result").assertDoesNotExist()
    }

    @Test fun shareIncludesReadableSquareAndCanonicalText() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val text = "https://abastevo.com.br/precos/mt/cuiaba/"
        val intent = SurveyShare.create(
            context, text, "Cuiabá, MT", "Gasolina comum · 50 L", "R$ 9,00 a menos",
            "Mínimo e média da cidade", "ANP, 13–19 dez. 2026",
        )
        assertTrue(intent.type == "image/png" && intent.getStringExtra(android.content.Intent.EXTRA_TEXT) == text)
        val uri = requireNotNull(intent.clipData?.getItemAt(0)?.uri)
        assertTrue(uri.scheme == "content" && uri.path?.startsWith("/survey_share/") == true)
        val image = context.contentResolver.openInputStream(uri).use { android.graphics.BitmapFactory.decodeStream(it) }
        assertTrue(image.width == 1080 && image.height == 1080)
        image.recycle()
    }

    @Test fun largeTypeKeepsActionsAccessible() {
        show(1.6f)
        compose.onNodeWithTag("home_savings_share").assertHasClickAction().assertIsDisplayed()
        compose.onNodeWithTag("home_simulate").assertHasClickAction().assertIsDisplayed()
    }
}
