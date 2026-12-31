package com.anpfuel.app.ui.coins

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.mapper.DistanceFormatter
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.community.DriversState
import com.anpfuel.app.ui.community.MonthlyRankingActions
import com.anpfuel.app.ui.community.MonthlyRankingContent
import com.anpfuel.app.ui.community.initialsOf
import com.anpfuel.app.ui.header.AbastevoHeader
import com.anpfuel.app.ui.privacy.PrivacyDocumentLinks
import com.anpfuel.app.ui.stations.StationPageContent
import com.anpfuel.app.ui.stations.StationPageState
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.coins.AreaStanding
import com.anpfuel.domain.coins.CityGoal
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
import com.anpfuel.domain.coins.MissionBoard
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MonthlyDriver
import com.anpfuel.domain.coins.MonthlyRanking
import com.anpfuel.domain.coins.NoCoinsYet
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.PriceSentSummary
import com.anpfuel.domain.coins.RankingBoard
import com.anpfuel.domain.coins.SentCoins
import com.anpfuel.domain.coins.SentGoal
import com.anpfuel.domain.coins.SentStation
import com.anpfuel.domain.coins.StationGuardian
import com.anpfuel.domain.coins.coinDay
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.maps.engine.MapPixel
import java.text.NumberFormat
import java.time.Instant
import java.time.YearMonth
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
    private val city = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Sorriso")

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
            wallet.stationsToday(now), CoinsMovements.of(wallet.visits, emptyList()), lastKnownAt, lastKnownAt?.let { CoinsFailure.OFFLINE },
            paused = !wallet.enabled),
        today = today,
        readAt = now,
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

    private fun stationPage(state: StationPageState, opened: MutableList<String> = mutableListOf(), dark: Boolean = false, font: Float = 1f) = show(dark, font) {
        StationPageContent(
            state, onBack = {}, onRetry = {}, onFuel = {}, onSignIn = {}, onUpdatePrice = { _, _ -> }, onRoute = {},
            onGuardian = { opened += "profile" }, avatar = { driver, _ -> Text(initialsOf(driver).orEmpty()) },
        )
    }

    /** B-BR-COIN-24. */
    @Test fun theStationPageNamesItsGuardianAndOpensTheProfile() {
        val opened = mutableListOf<String>()
        val guardian = StationGuardian(DriverProfile("rph3-qv4s-7ckw", 9, false, "Ana Lima"), 9)
        stationPage(StationPageState(name = "Synthetic station 1", loading = false, guardian = guardian), opened, dark = true, font = 2f)
        scrollTo("Ana Lima")
        val row = compose.onNode(hasText("Ana Lima") and hasClickAction())
        row.assert(hasText(context.getString(R.string.coins_station_guardian)))
            .assert(hasText(context.resources.getQuantityString(R.plurals.coins_guardian_days, 9, 9)))
            .assert(hasText("AL"))
        row.performClick()
        assertEquals(listOf("profile"), opened)
    }

    @Test fun aStationWithoutAGuardianSaysNothingAboutOne() {
        stationPage(StationPageState(name = "Synthetic station 1", loading = false))
        scrollTo(context.getString(R.string.station_page_community_empty))
        compose.onNodeWithText(context.getString(R.string.coins_station_guardian)).assertDoesNotExist()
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

    /** B-BR-COIN-09. */
    @Test fun aFullDayShowsTheMissionsWithoutAnAmount() {
        val routes = mutableListOf<String>()
        val full = wallet().run { copy(limits = limits.copy(dayVisits = 3)) }
        section(CoinsProgram.Joined(65, 20, full), listOf(mission(1, 350.0), mission(2, 800.0)), routes)
        compose.onNodeWithText(context.getString(R.string.coins_mission_nearest)).assertIsDisplayed()
        scrollTo("Synthetic station 2")
        compose.onNodeWithContentDescription(context.resources.getQuantityString(R.plurals.coins_worth, 20, 20)).assertDoesNotExist()
        compose.onNodeWithText("+20").assertDoesNotExist()
        scrollTo(context.getString(R.string.coins_room_day_full))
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

    @Test fun theLocationNoticeLeadsToTheSettingsOnlyWhenAndroidAsksNoMore() {
        var taps = 0
        val settings = mutableStateOf(false)
        val state = walletState(wallet()).copy(preciseLocation = false)
        show { CoinsWalletContentScreen(state, CoinsWalletActions(allowLocation = { taps++ }), locationInSettings = settings.value) }
        compose.onNodeWithText(context.getString(R.string.coins_location_allow)).performClick()
        compose.runOnIdle { settings.value = true }
        compose.onNodeWithText(context.getString(R.string.coins_location_allow)).assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.capture_open_location_settings)).performClick()
        assertEquals(2, taps)
    }

    @Test fun someoneWhoLeftIsInvitedAndNotSentToTheCamera() {
        var joins = 0
        val left = mutableStateOf(walletState(wallet(joined = false)))
        show { CoinsWalletContentScreen(left.value, CoinsWalletActions(join = { joins++ })) }
        val join = context.getString(R.string.coins_join_action)
        scrollTo(join)
        compose.onNodeWithText(join).performClick()
        scrollTo(context.getString(R.string.coins_see_rules))
        compose.onNodeWithText(context.getString(R.string.coins_inform_price)).assertDoesNotExist()
        // The exchange of a kept balance stays beside the invitation.
        compose.runOnIdle { left.value = walletState(wallet(1240, joined = false)) }
        scrollTo(context.getString(R.string.coins_exchange, 100))
        scrollTo(join)
        compose.onNodeWithText(join).performClick()
        assertEquals(2, joins)
        val balance = NumberFormat.getIntegerInstance(context.resources.configuration.locales[0]).format(1240)
        scrollTo(balance)
    }

    @Test fun oldValuesAreMarkedAndSpendNothing() {
        var retries = 0
        show(dark = true) { CoinsWalletContentScreen(walletState(wallet(120), lastKnownAt = now), CoinsWalletActions(retry = { retries++ })) }
        compose.onNodeWithText(context.getString(R.string.action_retry)).performClick()
        assertEquals(1, retries)
        val button = context.getString(R.string.coins_exchange, 100)
        scrollTo(button)
        compose.onNodeWithText(button).assertIsNotEnabled()
        // The reason stays beside the button, not only in the message that goes away.
        compose.onNodeWithText(context.getString(R.string.coins_error_offline)).assertExists()
        scrollTo(context.getString(R.string.coins_see_rules))
        compose.onNodeWithText(context.getString(R.string.coins_leave)).assertDoesNotExist()
    }

    /** B-BR-COIN-19. */
    @Test fun whileTheProgramIsOffTheWalletIsToLookAtAndToLeave() {
        val left = mutableListOf<String>()
        val off = wallet(120).run { copy(enabled = false, offers = offers.map { it.copy(available = false, reason = CoinsExchangeReason.OFF) }) }
        show { CoinsWalletContentScreen(walletState(off), CoinsWalletActions(contribute = { left += "price" }, leave = { left += "leave" })) }
        compose.onNodeWithText("120").assertIsDisplayed()
        scrollTo(context.getString(R.string.coins_leave))
        compose.onNodeWithText(context.getString(R.string.coins_exchange, 100)).assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.coins_inform_price)).assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.coins_join_action)).assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.coins_leave)).performClick()
        compose.onNodeWithText(context.getString(R.string.coins_leave_confirm)).performClick()
        assertEquals(listOf("leave"), left)
    }

    @Test fun theQuietRowNamesTheBalance() {
        var opened = 0
        show { PausedCoinsRow(CoinsProgram.Paused(65, 0, joined = true, wallet = null)) { opened++ } }
        compose.onNodeWithText(context.resources.getQuantityString(R.plurals.coins_balance, 65, 65)).performClick()
        assertEquals(1, opened)
    }

    @Test fun moreDaysThanNeededReadAsDone() {
        val early = wallet(120).run {
            copy(firstExchange = CoinsFirstExchange(false, now.plusSeconds(90_000), 4, 5, 6, 3), offers = offers.map { it.copy(available = false, reason = CoinsExchangeReason.FIRST_EXCHANGE) })
        }
        show { CoinsWalletContentScreen(walletState(early), CoinsWalletActions()) }
        scrollTo(context.getString(R.string.coins_step_days, 3, 3))
        compose.onNodeWithText(context.getString(R.string.coins_step_visits, 4, 5)).assertExists()
    }

    /** B-BR-COIN-20: who has a wallet reads that the deletion ends it. */
    @Test fun theDeletionNamesTheCoinsOnlyToWhoHasThem() {
        val coins = mutableStateOf(false)
        show { com.anpfuel.app.ui.auth.ConfirmAccountDeletion(coins.value, {}, {}) }
        val note = context.getString(R.string.coins_delete_note)
        compose.onNodeWithText(note, substring = true).assertDoesNotExist()
        compose.runOnIdle { coins.value = true }
        compose.onNodeWithText(note, substring = true).assertExists()
    }

    /** B-BR-STORE-09: the store goes on charging after the deletion, so everybody reads where to cancel first. */
    @Test fun theDeletionSaysToCancelTheStoreSubscriptionFirst() {
        val coins = mutableStateOf(false)
        show { com.anpfuel.app.ui.auth.ConfirmAccountDeletion(coins.value, {}, {}) }
        val note = context.getString(R.string.auth_delete_subscription_note)
        assertTrue(note.contains("Google Play"))
        compose.onNodeWithText(note, substring = true).assertIsDisplayed()
        compose.runOnIdle { coins.value = true }
        compose.onNodeWithText(note, substring = true).assertExists()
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

    @Test fun theTermsOpenBeforeJoiningAndFromTheRules() {
        val opened = mutableListOf<String>()
        var browser = true
        val handler = object : UriHandler {
            override fun openUri(uri: String) {
                if (!browser) throw IllegalArgumentException("no browser")
                opened += uri
            }
        }
        show {
            CompositionLocalProvider(LocalUriHandler provides handler) { CoinsJoinContent(CoinsJoinUiState(), {}, {}) }
        }
        val terms = context.getString(R.string.coins_terms)
        compose.onNodeWithText(terms).performScrollTo().performClick()
        assertEquals(listOf(PrivacyDocumentLinks.COINS_TERMS), opened)
        browser = false
        compose.onNodeWithText(terms).performClick()
        val address = context.getString(R.string.privacy_document_open_failed, PrivacyDocumentLinks.COINS_TERMS)
        compose.onNodeWithText(address).performScrollTo().assertIsDisplayed()
        browser = true
        compose.onNodeWithText(context.getString(R.string.coins_see_rules)).performScrollTo().performClick()
        compose.onAllNodes(hasText(terms))[1].performClick()
        assertEquals(List(2) { PrivacyDocumentLinks.COINS_TERMS }, opened)
    }

    private fun sent(coins: SentCoins, goal: SentGoal? = null, next: CommunityMission? = mission(2, 800.0)) =
        PriceSent("x", "Synthetic station 1", PriceSentSummary(goal, coins, null, mission(1, 350.0), 9, next))

    @Test fun aSentPriceCelebratesOnlyWhatIsKnown() {
        var next = 0
        var done = 0
        val price = mutableStateOf(sent(SentCoins.Pending(20), SentGoal.HalfReached(CityGoal(city, 48, 6, 12))))
        show { PriceSentScreen(price.value, { next++ }, { done++ }, {}) }
        compose.onNodeWithText(context.getString(R.string.coins_goal_half, "Sorriso")).assertExists()
        compose.onNodeWithText(context.resources.getQuantityString(R.plurals.coins_a11y_pending, 20, 20).replace("20", "+20")).assertExists()
        compose.onNodeWithText(context.getString(R.string.coins_next_mission_go)).performClick()
        assertEquals(1, next)
        compose.runOnIdle { price.value = sent(SentCoins.None(NoCoinsYet.NO_LOCATION), next = null) }
        // Without a goal read there is no ring, and without another mission no way to it.
        compose.onNodeWithText(context.getString(R.string.coins_sent_thanks)).assertExists()
        compose.onNodeWithText(context.getString(R.string.coins_sent_no_location)).assertExists()
        compose.onNodeWithText(context.getString(R.string.coins_next_mission_go)).assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.coins_done)).performClick()
        assertEquals(1, done)
    }

    @Test fun onItsSideTheCelebrationScrollsWithItsButtons() {
        var done = 0
        val side = android.content.res.Configuration(context.resources.configuration).apply { screenHeightDp = 360; screenWidthDp = 800 }
        show {
            CompositionLocalProvider(androidx.compose.ui.platform.LocalConfiguration provides side) {
                androidx.compose.foundation.layout.Box(androidx.compose.ui.Modifier.height(360.dp)) { PriceSentScreen(sent(SentCoins.Pending(20)), {}, { done++ }, {}) }
            }
        }
        compose.onNodeWithText(context.getString(R.string.coins_done)).performScrollTo().performClick()
        assertEquals(1, done)
    }

    private fun mapState(vararg missions: CommunityMission, selected: Int = 0, sent: SentStation? = null) = MissionsMapUiState(
        MissionBoard.of(MissionList(20, missions.toList())), missions.getOrNull(selected), sent, DayUse(1, 3), loading = false, today = today,
    )

    @Test fun theMapListIsTheWayWithoutTheMarkers() {
        val chosen = mutableListOf<String>()
        var route = 0
        var price: String? = null
        val actions = MissionsMapActions(onSelect = chosen::add, onRoute = { route++ }, onInformPrice = { price = it })
        val state = mapState(mission(1, 350.0), mission(2, 800.0))
        show { MissionsMapContent(state, mapReady = true, actions = actions) }
        compose.onNodeWithText(context.getString(R.string.coins_route)).performClick()
        compose.onNodeWithText(context.getString(R.string.community_hero_cta)).performClick()
        assertEquals(1, route)
        assertEquals(mission(1, null).stationId, price)
        compose.onNodeWithText("Synthetic Station 2", substring = true, ignoreCase = true).performScrollTo().performClick()
        assertEquals(listOf(mission(2, null).stationId), chosen)
    }

    @Test fun aStationWithoutAPointHasNoRoute() {
        show { MissionsMapContent(mapState(mission(1, 350.0).copy(latitude = null, longitude = null)), mapReady = true, actions = MissionsMapActions()) }
        compose.onNodeWithText(context.getString(R.string.coins_no_point)).assertExists()
        compose.onNodeWithText(DistanceFormatter.format(350.0, context.resources.configuration.locales[0]), substring = true).assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.coins_route)).assertDoesNotExist()
    }

    @Test fun theMarkerSaysItsStationAndIsChosen() {
        val chosen = mutableListOf<String>()
        val first = mission(1, 350.0)
        val second = mission(2, 800.0).copy(latitude = -12.6)
        val at = mapOf(first.pin!! to MapPixel(300.0, 400.0), second.pin!! to MapPixel(300.0, 700.0))
        show { MissionMarkers(mapState(first, second), { at }, IntRect(0, 0, 2_000, 2_000), chosen::add) }
        val worth = context.resources.getQuantityString(R.plurals.coins_worth, 20, 20)
        compose.onNodeWithContentDescription("Synthetic Station 2, $worth", ignoreCase = true).performClick()
        assertEquals(listOf(second.stationId), chosen)
    }

    /** B-BR-COIN-09. */
    @Test fun aFullDayLeavesTheMapWithoutAmounts() {
        val chosen = mutableListOf<String>()
        val first = mission(1, 350.0)
        val second = mission(2, 800.0).copy(latitude = -12.6)
        val state = mapState(first, second).run { copy(board = board.copy(coins = null), day = DayUse(3, 3)) }
        val at = mapOf(first.pin!! to MapPixel(300.0, 400.0), second.pin!! to MapPixel(300.0, 700.0))
        show {
            MissionsMapContent(state, mapReady = true, actions = MissionsMapActions()) {
                MissionMarkers(state, { at }, IntRect(0, 0, 2_000, 2_000), chosen::add)
            }
        }
        compose.onNodeWithText("+20").assertDoesNotExist()
        compose.onNodeWithContentDescription("Synthetic Station 2", ignoreCase = true).performClick()
        assertEquals(listOf(second.stationId), chosen)
        compose.onNodeWithText("Synthetic Station 2", substring = true, ignoreCase = true).performScrollTo().assertIsDisplayed()
    }

    @Test fun afterAPriceTheNextMissionIsOneTapAway() {
        var done = 0
        val route = mutableListOf<String>()
        val state = mapState(mission(2, 800.0), sent = SentStation(mission(1, null).stationId, SentCoins.Checking, mission(1, 350.0)))
        show(dark = true) { MissionsMapContent(state, mapReady = true, actions = MissionsMapActions(onRoute = { route += it.stationId }, onDone = { done++ })) }
        compose.onNodeWithText(context.getString(R.string.coins_sent_checking)).assertExists()
        compose.onNodeWithText(context.getString(R.string.coins_next_go)).performClick()
        compose.onNodeWithText(context.getString(R.string.coins_done)).performClick()
        assertEquals(listOf(mission(2, null).stationId), route)
        assertEquals(1, done)
    }

    @Test fun aPriceOnTheMapInvitesWhoDidNotJoin() {
        var joins = 0
        val coins = mutableStateOf<SentCoins>(SentCoins.None(NoCoinsYet.NOT_JOINED))
        show {
            val state = mapState(mission(2, 800.0), sent = SentStation(mission(1, null).stationId, coins.value, mission(1, 350.0)))
            MissionsMapContent(state, mapReady = true, actions = MissionsMapActions(onJoin = { joins++ }))
        }
        compose.onNodeWithText(context.getString(R.string.coins_room_join)).assertHasClickAction().performClick()
        assertEquals(1, joins)
        compose.runOnIdle { coins.value = SentCoins.None(NoCoinsYet.DAY_FULL) }
        compose.onNodeWithText(context.getString(R.string.coins_room_day_full)).assertHasNoClickAction()
    }

    @Test fun theRankingKeepsTheTabsOfTheApp() {
        val tabs = mutableListOf<String>()
        show(font = 2f) { MonthlyRankingContent(DriversState(DriverArea.CITY), YearMonth.of(2026, 12), city, MonthlyRankingActions(onTab = tabs::add)) { _, _, _ -> } }
        compose.onNodeWithContentDescription(context.getString(R.string.nav_community)).assertIsSelected().performClick()
        compose.onNodeWithContentDescription(context.getString(R.string.nav_map)).performClick()
        assertEquals(listOf(Routes.COMMUNITY, Routes.MAP), tabs)
    }

    @Test fun thePodiumAndTheRowsOpenProfiles() {
        val month = YearMonth.of(2026, 12)
        fun board(people: Int, place: Int?): RankingBoard {
            val drivers = (1..people).map { MonthlyDriver(it, 30 - it, DriverProfile("aaaa-bbbb-%04d".format(it), 1, false, "Person $it")) }
            val own = OwnStanding(month, AreaStanding(place, if (place == null) 0 else 1, null), AreaStanding(null, null), AreaStanding(null, null), emptyList())
            return RankingBoard.of(MonthlyRanking(month, drivers), DriverArea.CITY, null, own)
        }
        val opened = mutableListOf<String?>()
        var mine = 0
        val state = mutableStateOf(DriversState(DriverArea.CITY, board = board(20, 37)))
        val actions = MonthlyRankingActions(onDriver = { opened += it.publicName }, onMine = { mine++ })
        show { MonthlyRankingContent(state.value, month, city, actions) { _, _, _ -> } }
        compose.onNodeWithContentDescription("Person 1,", substring = true).performClick()
        compose.onNode(hasScrollAction()).performScrollToNode(hasText("Person 4"))
        compose.onNodeWithText("Person 4").performClick()
        assertEquals(listOf<String?>("Person 1", "Person 4"), opened)
        val you = context.getString(R.string.coins_you)
        compose.onNode(hasScrollAction()).performScrollToNode(hasText(you))
        compose.onNodeWithText(you).performClick()
        assertEquals(1, mine)
        compose.runOnIdle { state.value = DriversState(DriverArea.CITY, board = board(0, null)) }
        compose.onNodeWithText(context.getString(R.string.coins_ranking_empty)).assertExists()
        compose.onNodeWithText(you).assertDoesNotExist()
    }
}
