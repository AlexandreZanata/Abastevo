package com.anpfuel.app.ui.coins

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasScrollAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.header.AbastevoHeader
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.coins.CoinVisit
import com.anpfuel.domain.coins.CoinVisitReason
import com.anpfuel.domain.coins.CoinVisitState
import com.anpfuel.domain.coins.CoinsExchangeReason
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsFirstExchange
import com.anpfuel.domain.coins.CoinsLimits
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsMovements
import com.anpfuel.domain.coins.CoinsOffer
import com.anpfuel.domain.coins.CoinsPolicyV1
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.domain.coins.CommunityTab
import com.anpfuel.domain.coins.ExchangeCard
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.coinDay
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class CoinsScreensTest {
    @get:Rule val compose = createComposeRule()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val now = Instant.parse("2026-12-22T13:00:00Z")
    private val today = coinDay(now)

    private fun show(dark: Boolean = false, font: Float = 1f, content: @Composable () -> Unit) = compose.setContent {
        val density = LocalDensity.current
        CompositionLocalProvider(LocalDensity provides Density(density.density, font)) {
            AnpFuelTheme(darkTheme = dark, content = content)
        }
    }

    private fun mission(n: Int, meters: Double?) =
        CommunityMission("00000000-0000-4000-8000-00000000000$n", "Synthetic station $n", -12.5, -55.7, meters, today.minusDays(9))

    private fun wallet(balance: Int = 65, joined: Boolean = true): CoinsWallet {
        val reason = if (balance >= 100) CoinsExchangeReason.OK else CoinsExchangeReason.INSUFFICIENT_BALANCE
        return CoinsWallet(
            true, CoinsPolicyV1.TERMS_VERSION, CoinsMembership(joined), balance, 20, CoinsLimits(1, 3, null, 45, 100, null),
            CoinsFirstExchange(true, null, 5, 5, 3, 3), listOf(CoinsOffer("premium-7d", 100, 7, balance >= 100, reason)), null,
            listOf(
                CoinVisit("v1", "s1", "Synthetic station 1", now, CoinVisitState.PENDING, 20, null, false, null),
                CoinVisit("v2", "s2", "Synthetic station 2", now.minusSeconds(90_000), CoinVisitState.CLOSED, 0, CoinVisitReason.NO_LOCATION, false, null),
            ),
        )
    }

    private fun walletState(wallet: CoinsWallet, lastKnownAt: Instant? = null) = CoinsWalletUiState(
        CoinsWalletContent.Wallet(wallet.balance, wallet.pendingCoins, wallet.membership.joined, wallet, ExchangeCard.of(wallet, now),
            CoinsMovements.of(wallet.visits, emptyList()), lastKnownAt, lastKnownAt?.let { CoinsFailure.OFFLINE }),
        today = today,
    )

    private fun scrollTo(text: String) {
        compose.onNode(hasScrollAction()).performScrollToNode(hasText(text))
    }

    private fun section(program: CoinsProgram, missions: List<CommunityMission>, routes: MutableList<String>, font: Float = 1f) {
        val tab = CommunityTab.of(program, MissionList(20, missions), null, now) as CommunityTab.WithCoins
        show(font = font) {
            LazyColumn(contentPadding = PaddingValues(16.dp)) {
                communityCoins(tab, false, today, "SORRISO", { routes += it }, { routes += "ranking" })
            }
        }
    }

    @Test fun missionsLeadToCaptureMapAndWallet() {
        val routes = mutableListOf<String>()
        section(CoinsProgram.Joined(65, 20, wallet()), listOf(mission(1, 350.0), mission(2, 800.0)), routes)
        compose.onNodeWithText(context.getString(R.string.coins_mission_nearest)).assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.community_hero_cta)).performClick()
        scrollTo("Synthetic station 2")
        compose.onNodeWithText("Synthetic station 2").performClick()
        compose.onNodeWithContentDescription(context.getString(R.string.coins_missions_map)).performClick()
        val balance = context.resources.getQuantityString(R.plurals.coins_balance, 65, 65)
        scrollTo(balance)
        compose.onNodeWithText(balance).performClick()
        scrollTo(context.getString(R.string.coins_ranking_tile))
        compose.onNodeWithText(context.getString(R.string.coins_ranking_tile)).performClick()
        assertEquals(
            listOf(Routes.capture(mission(1, null).stationId), Routes.missionsMap(mission(2, null).stationId), Routes.missionsMap(), Routes.COINS_WALLET, "ranking"),
            routes,
        )
    }

    @Test fun withoutPositionTheHeroNamesTheCityAndTheTileInvites() {
        val routes = mutableListOf<String>()
        section(CoinsProgram.NotJoined(signedIn = false), listOf(mission(1, null)), routes, font = 2f)
        compose.onNodeWithText(context.getString(R.string.coins_mission_in_city, "Sorriso")).assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.coins_mission_nearest)).assertDoesNotExist()
        scrollTo(context.getString(R.string.coins_room_join))
        scrollTo(context.getString(R.string.coins_tile_join))
        compose.onNodeWithText(context.getString(R.string.coins_tile_join)).performClick()
        assertEquals(listOf(Routes.COINS_JOIN), routes)
    }

    @Test fun noMissionBringsTheUsualInvitation() {
        val routes = mutableListOf<String>()
        section(CoinsProgram.Joined(65, 20, wallet()), emptyList(), routes)
        compose.onNodeWithText(context.getString(R.string.community_hero_cta)).performClick()
        compose.onNodeWithText(context.getString(R.string.coins_missions_title)).assertDoesNotExist()
        assertEquals(listOf(Routes.CAPTURE), routes)
    }

    @Test fun thePillTakesThePlaceOfTheProfileButton() {
        var opened = 0
        show { AbastevoHeader({}, {}, coins = com.anpfuel.app.ui.header.HeaderCoins(65) { opened++ }) }
        val balance = context.resources.getQuantityString(R.plurals.coins_balance, 65, 65)
        compose.onNodeWithContentDescription(context.getString(R.string.coins_pill_open, balance)).assertHasClickAction().performClick()
        assertEquals(1, opened)
        compose.onNodeWithContentDescription(context.getString(R.string.nav_profile)).assertDoesNotExist()
    }

    @Test fun anExchangeNeedsAConfirmation() {
        var exchanges = 0
        show { CoinsWalletContentScreen(walletState(wallet(120)), CoinsWalletActions(exchange = { exchanges++ })) }
        val button = context.getString(R.string.coins_exchange, 100)
        scrollTo(button)
        compose.onNodeWithText(button).performClick()
        assertEquals(0, exchanges)
        compose.onNodeWithText(context.getString(R.string.coins_exchange_title, 100)).assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.coins_exchange_confirm)).performClick()
        assertEquals(1, exchanges)
    }

    @Test fun withoutEnoughCoinsTheActionIsToReportAPrice() {
        var contributions = 0
        show(font = 2f) { CoinsWalletContentScreen(walletState(wallet()), CoinsWalletActions(contribute = { contributions++ })) }
        scrollTo(context.getString(R.string.coins_inform_price))
        compose.onNodeWithText(context.getString(R.string.coins_inform_price)).performClick()
        assertEquals(1, contributions)
        val row = context.getString(R.string.coins_yesterday) + " · " + context.getString(R.string.coins_reason_no_location)
        compose.onNode(hasScrollAction()).performScrollToNode(hasText(row, substring = true))
        compose.onNodeWithText(row).assertIsDisplayed()
    }

    @Test fun oldValuesAreMarkedAndSpendNothing() {
        var retries = 0
        show(dark = true) { CoinsWalletContentScreen(walletState(wallet(120), lastKnownAt = now), CoinsWalletActions(retry = { retries++ })) }
        compose.onNodeWithText(context.getString(R.string.action_retry)).performClick()
        assertEquals(1, retries)
        val button = context.getString(R.string.coins_exchange, 100)
        scrollTo(button)
        compose.onNodeWithText(button).assertIsNotEnabled()
        scrollTo(context.getString(R.string.coins_see_rules))
        compose.onNodeWithText(context.getString(R.string.coins_leave)).assertDoesNotExist()
    }

    @Test fun joiningExplainsTheRulesAndARefusal() {
        var joins = 0
        show(font = 2f) { CoinsJoinContent(CoinsJoinUiState(error = CoinsFailure.DEVICE_IN_USE), {}, { joins++ }) }
        compose.onNodeWithText(context.getString(R.string.coins_error_device)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.coins_join_action)).performScrollTo().performClick()
        assertEquals(1, joins)
        compose.onNodeWithText(context.getString(R.string.coins_see_rules)).performScrollTo().performClick()
        compose.onNodeWithText(context.getString(R.string.coins_rules_worth)).assertExists()
        compose.onNodeWithText(context.getString(R.string.coins_rules_close)).performClick()
        assertTrue(compose.onAllNodes(hasText(context.getString(R.string.coins_rules_worth))).fetchSemanticsNodes().isEmpty())
    }
}
