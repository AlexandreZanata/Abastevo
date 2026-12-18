package com.anpfuel.app.ui.community

import androidx.activity.compose.setContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.asAndroidBitmap
import android.graphics.Bitmap
import java.io.File
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.layout.padding
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.MainActivity
import com.anpfuel.app.R
import com.anpfuel.app.community.CommunityHelpfulnessPanel
import com.anpfuel.app.community.CommunityHelpfulnessUiState
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.community.*
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class CommunityFeedScreenTest {
    @get:Rule val compose = createAndroidComposeRule<MainActivity>()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val city = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Sorriso")
    private val item = CommunityFeedItem("00000000-0000-0000-0000-000000000001", "Synthetic station", FuelProduct.ETHANOL, 3981,
        Instant.parse("2026-10-06T12:00:00Z"), Instant.parse("2026-10-07T12:00:00Z"), 1, 0, "LOW", 1)
    private fun render(state: CommunityFeedUiState, dark: Boolean = false, font: Float = 1f,
        navigate: (String) -> Unit = {}, sort: (FeedSort) -> Unit = {}, fuel: (FuelProduct) -> Unit = {}) {
        // The shared survey-week header resolves its ViewModel from the Hilt activity.
        setActivityContent {
            val density = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides Density(density.density, font)) {
                AnpFuelTheme(darkTheme = dark) {
                    CommunityFeedContent(state, dark, navigate, fuel, sort, {}, {})
                }
            }
        }
    }
    @Test fun lightFeedShowsExactMoneyAndStationRoute() {
        var route: String? = null
        render(CommunityFeedUiState(city = city, fuel = FuelProduct.ETHANOL, loading = false, items = listOf(item)), navigate = { route = it })
        compose.onNodeWithText("Sorriso, MT").assertIsDisplayed()
        capture("community-feed-light.png")
        compose.onNodeWithText("R$", substring = true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("3,981", substring = true).assertExists()
        compose.onNodeWithText("Synthetic station").performClick()
        assertEquals(Routes.stationPage(item.stationId, FuelProduct.ETHANOL), route)
    }
    @Test fun darkFeedRetainsCardsDuringNetworkFailure() {
        render(CommunityFeedUiState(city = city, fuel = FuelProduct.ETHANOL, loading = false, failed = true, items = listOf(item)), dark = true)
        scrollFeedTo(hasText(context.getString(R.string.feed_unavailable))).assertIsDisplayed()
        capture("community-feed-dark.png")
        scrollFeedTo(hasText("Synthetic station")).assertIsDisplayed()
    }
    @Test fun staleSnapshotShowsAgeHintAndStandardPriceLabel() {
        render(CommunityFeedUiState(city = city, fuel = FuelProduct.ETHANOL, loading = false, stale = true, items = listOf(item)))
        compose.onNodeWithText(context.getString(R.string.feed_standard_prices)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.feed_cached_hint)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Synthetic station").performScrollTo().assertIsDisplayed()
        capture("opt-community-stale.png")
    }

    @Test fun noCoverageNeverInventsPricesAndOpensCaptureForContribution() {
        var route: String? = null
        render(CommunityFeedUiState(city = city, loading = false), navigate = { route = it })
        val emptyTitle = hasText(context.getString(R.string.feed_empty_title))
        scrollFeedTo(emptyTitle).assertIsDisplayed()
        compose.onNodeWithText("R$", substring = true).assertDoesNotExist()
        val emptyAction = hasText(context.getString(R.string.community_action_contribute)) and hasAnySibling(emptyTitle)
        scrollFeedTo(emptyAction).assertIsDisplayed().performClick()
        assertEquals(Routes.CAPTURE, route)
    }
    @Test fun filtersAndCitySelectorRemainAccessibleAtLargeFont() {
        var selected: FeedSort? = null
        var fuel: FuelProduct? = null
        var route: String? = null
        render(CommunityFeedUiState(city = city, loading = false), font = 2f, sort = { selected = it }, fuel = { fuel = it }, navigate = { route = it })
        scrollFeedTo(hasText(context.getString(R.string.feed_recent))).assertIsDisplayed().performClick()
        compose.onNodeWithText(context.getString(R.string.feed_cheapest)).performScrollTo().performClick()
        assertEquals(FeedSort.CHEAPEST, selected)
        val gasoline = context.getString(FuelProductI18n.toStringRes(FuelProduct.GASOLINE_REGULAR))
        scrollFeedTo(hasText(gasoline)).assertIsDisplayed().performClick()
        compose.onNodeWithText(context.getString(FuelProductI18n.toStringRes(FuelProduct.ETHANOL))).performScrollTo().performClick()
        assertEquals(FuelProduct.ETHANOL, fuel)
        compose.onNodeWithText("Sorriso, MT").performClick()
        assertEquals(Routes.LOCATION, route)
    }
    @Test fun authorSeesTheCountsReadOnlyWithTheOwnershipLabel() {
        // B-BR-C07: the author gets the same row, read only, with the label where the report would be.
        renderHelpfulness(CommunityHelpfulnessUiState.OwnContribution(3, 1))
        compose.onNodeWithText(context.getString(R.string.community_own_contribution)).assertIsDisplayed()
        compose.onNodeWithContentDescription(context.getString(R.string.community_helpful_counts, 3L, 1L)).assertIsDisplayed()
        compose.onNodeWithContentDescription(context.getString(R.string.community_helpful_helpful)).assertDoesNotExist()
        compose.onNodeWithContentDescription(context.getString(R.string.community_helpful_report)).assertDoesNotExist()
        compose.onNodeWithContentDescription(context.getString(R.string.community_confirm_price)).assertDoesNotExist()
        capture("helpfulness-own.png")
    }

    @Test fun votingIsOneRowOfIconsAndTheChosenThumbRemovesTheVote() {
        // B-BR-C07: icons like the forum, the filled thumb is the choice, no raw choice text.
        val calls = mutableListOf<String>()
        renderHelpfulness(
            CommunityHelpfulnessUiState.Content("synthetic", 1, "synthetic", 1, 0, 1, null, "HELPFUL", false),
            onVote = { calls += "vote:$it" },
            onRemove = { calls += "remove" },
            onReport = { calls += "report" },
            onConfirm = { calls += "confirm" },
        )
        fun icon(label: Int) = compose.onNodeWithContentDescription(context.getString(label))
        val helpful = icon(R.string.community_helpful_helpful).assertIsOn()
        val notHelpful = icon(R.string.community_helpful_not_helpful).assertIsOff()
        val rowTop = helpful.fetchSemanticsNode().boundsInRoot.center.y
        for (label in listOf(R.string.community_helpful_not_helpful, R.string.community_confirm_price, R.string.community_helpful_report)) {
            assertEquals(rowTop, icon(label).fetchSemanticsNode().boundsInRoot.center.y, 2f)
        }
        compose.onNodeWithText("HELPFUL", substring = true).assertDoesNotExist()
        capture("helpfulness-voted.png")
        helpful.performClick()
        notHelpful.performClick()
        icon(R.string.community_confirm_price).performClick()
        icon(R.string.community_helpful_report).performClick()
        compose.runOnIdle { assertEquals(listOf("remove", "vote:NOT_HELPFUL", "confirm", "report"), calls) }
    }

    @Test fun aVoteInFlightKeepsTheRowInPlaceDisabled() {
        val state = androidx.compose.runtime.mutableStateOf<CommunityHelpfulnessUiState>(
            CommunityHelpfulnessUiState.Content("synthetic", 1, "synthetic", 2, 1, 3, null, null, false),
        )
        setActivityContent {
            AnpFuelTheme(darkTheme = false) {
                CommunityHelpfulnessPanel(state.value, {}, {}, {}, {}, {}, onConfirm = {})
            }
        }
        val helpful = compose.onNodeWithContentDescription(context.getString(R.string.community_helpful_helpful))
        helpful.assertIsEnabled()
        compose.runOnIdle { state.value = CommunityHelpfulnessUiState.Submitting }
        helpful.assertIsDisplayed().assertIsNotEnabled()
        compose.onNodeWithTag("community-helpfulness-row").assertIsDisplayed()
        compose.runOnIdle {
            state.value = CommunityHelpfulnessUiState.Content("synthetic", 1, "synthetic", 3, 1, 4, null, "HELPFUL", false)
        }
        helpful.assertIsEnabled().assertIsOn()
    }

    @Test fun forumCardIsDisplayedAndNavigatesToFeed() {
        var route: String? = null
        render(CommunityFeedUiState(city = city, loading = false), navigate = { route = it })
        compose.onNodeWithText(context.getString(R.string.forum_card_title)).assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.forum_card_description)).assertIsDisplayed()
        // The whole forum card opens the feed; its action label is the card's click label.
        compose.onNodeWithText(context.getString(R.string.forum_card_title)).performClick()
        assertEquals(Routes.FORUM_FEED, route)
    }

    private fun renderHelpfulness(
        state: CommunityHelpfulnessUiState,
        onVote: (String) -> Unit = {},
        onRemove: () -> Unit = {},
        onReport: () -> Unit = {},
        onConfirm: () -> Unit = {},
    ) {
        setActivityContent {
            AnpFuelTheme(darkTheme = false) {
                androidx.compose.material3.Surface {
                    CommunityHelpfulnessPanel(
                        state, onVote, onRemove, {}, onReport, {},
                        modifier = androidx.compose.ui.Modifier.padding(16.dp),
                        onConfirm = onConfirm,
                    )
                }
            }
        }
    }

    private fun scrollFeedTo(matcher: SemanticsMatcher): SemanticsNodeInteraction {
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(matcher)
        return compose.onNode(matcher)
    }

    private fun setActivityContent(content: @Composable () -> Unit) {
        compose.runOnUiThread { compose.activity.setContent(content = content) }
    }

    private fun capture(name: String) {
        val bitmap = compose.onRoot().captureToImage().asAndroidBitmap()
        File(context.cacheDir, name).outputStream().use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

}
