package com.anpfuel.app.ui.enterprise

import android.content.res.Configuration
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.application.enterprise.AdvanceBill
import com.anpfuel.application.enterprise.DriverPeriod
import com.anpfuel.application.enterprise.DriverReply
import com.anpfuel.application.enterprise.DriverTask
import com.anpfuel.application.enterprise.DriverViewState
import java.time.Instant
import java.time.LocalDate
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Real controls over an employee-only reply, with no network or personal data. */
@RunWith(AndroidJUnit4::class)
class EnterpriseDriverActionsDeviceTest {
    @get:Rule val compose = createComposeRule()
    @get:Rule(order = 1) val review = EnterpriseScreenReview(compose)
    private val day = LocalDate.of(2030, 11, 13)
    private fun id(n: Int) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private val sent = mutableListOf<DriverTask>()

    private fun render(
        task: DriverTask,
        result: DriverReply,
        locale: Locale = Locale.ENGLISH,
        content: @Composable (DriverActions) -> Unit
    ) {
        val app = InstrumentationRegistry.getInstrumentation().targetContext
        val configuration = Configuration(app.resources.configuration).apply { setLocale(locale) }
        val selected = app.createConfigurationContext(configuration)
        val actions = DriverActions(DriverViewState(task = task, result = result), true, true) { sent.add(it) }
        compose.setContent {
            CompositionLocalProvider(LocalContext provides selected, LocalConfiguration provides configuration) {
                ReviewTheme { Column(Modifier.verticalScroll(rememberScrollState())) { content(actions) } }
            }
        }
    }

    @Test fun anOpenReportRequestsWorkForTheSameIncident() {
        val id = id(1)
        render(DriverTask.Workshop(id, false), DriverReply.Order(id, "AVAILABLE", null, false)) { WorkshopCard(it, id) }
        compose.onNodeWithText("Request service with this report").performScrollTo().performClick()
        compose.runOnIdle { assertEquals(DriverTask.Workshop(id, true), sent.single()) }
    }

    @Test fun anOrderHoldHasNoDriverReleaseAction() {
        val id = id(1)
        render(DriverTask.Workshop(id, false), DriverReply.Order(id, "IN_EXECUTION", 23, true)) { WorkshopCard(it, id) }
        compose.onNodeWithText("This service order still blocks vehicle use.").assertIsDisplayed()
        compose.onNodeWithText("Request service with this report").assertDoesNotExist()
        compose.runOnIdle { assertTrue(sent.isEmpty()) }
    }

    @Test fun cancellationRequiresAnExplicitSecondTapForTheSelectedReservation() {
        val time = requireNotNull(DriverPeriod.parse(day.toString(), "08:00", "12:00"))
        val booking = DriverReply.Booking(id(2), time, "CONFIRMED")
        render(DriverTask.Schedule(id(1), day), DriverReply.Schedule(id(1), emptyList(), listOf(booking), Instant.now())) {
            ReservationCard(it, id(1))
        }
        compose.onNodeWithText("Cancel reservation").performScrollTo().performClick()
        compose.runOnIdle { assertTrue(sent.isEmpty()) }
        compose.onNodeWithText("Confirm cancellation").performScrollTo().performClick()
        compose.runOnIdle { assertEquals(DriverTask.Cancel(id(1), id(2)), sent.single()) }
    }

    @Test fun aBrazilianDriverRequestsAnAvailableInterval() {
        val time = requireNotNull(DriverPeriod.parse(day.toString(), "08:00", "12:00"))
        val schedule = DriverReply.Schedule(id(1), listOf(time), emptyList(), Instant.now())
        render(DriverTask.Schedule(id(1), day), schedule, Locale.forLanguageTag("pt-BR")) {
            ReservationCard(it, id(1))
        }
        val fields = compose.onAllNodes(hasSetTextAction())
        fields[0].performScrollTo().performTextReplacement("07:59")
        fields[1].performScrollTo().performTextReplacement("11:30")
        fields[2].performScrollTo().performTextReplacement("Coleta no depósito")
        compose.onNodeWithText("Solicitar reserva").assertIsNotEnabled()
        fields[0].performScrollTo().performTextReplacement("08:15")
        compose.onNodeWithText("Solicitar reserva").performScrollTo().performClick()
        val period = requireNotNull(DriverPeriod.parse(day.toString(), "08:15", "11:30"))
        compose.runOnIdle { assertEquals(DriverTask.Reserve(id(1), period, "Coleta no depósito"), sent.single()) }
    }

    @Test fun aBrazilianDriverCannotOverallocateTheAvailableAdvance() {
        val bill = AdvanceBill(id(4), day, "TOLL", 3250, 7)
        val row = DriverReply.Advance(id(3), day, 2, 12000, 1400, emptyList())
        val detail = DriverReply.Statement(row, listOf(bill), emptyList(), false)
        render(DriverTask.Statement(row.id), detail, Locale.forLanguageTag("pt-BR")) { AdvancesCard(it) }
        compose.onNode(hasClickAction() and hasText("2030-11-13", substring = true)).performScrollTo().performClick()
        val input = compose.onNode(hasSetTextAction()).performScrollTo()
        input.performTextReplacement("14,01")
        compose.onNodeWithText("Enviar proposta de acerto").assertIsNotEnabled()
        input.performTextReplacement("14,00")
        compose.onNodeWithText("Enviar proposta de acerto").performScrollTo().performClick()
        compose.runOnIdle { assertEquals(DriverTask.Offer(row.id, row.revision, bill, 1400), sent.single()) }
    }

    @Test fun aPartialProposalKeepsBothRevisionsAndDoesNotPayTheCost() {
        val bill = AdvanceBill(id(4), day, "TOLL", 3250, 7)
        val row = DriverReply.Advance(id(3), day, 2, 12000, 10000, emptyList())
        render(DriverTask.Statement(row.id), DriverReply.Statement(row, listOf(bill), emptyList(), false)) { AdvancesCard(it) }
        compose.onNode(hasClickAction() and hasText("2030-11-13", substring = true)).performScrollTo().performClick()
        val input = compose.onNode(hasSetTextAction()).performScrollTo()
        input.performTextReplacement("32.51")
        compose.onNodeWithText("Submit proposal").assertIsNotEnabled()
        input.performTextReplacement("12.00")
        compose.onNodeWithText("Submit proposal").performScrollTo().performClick()
        compose.runOnIdle { assertEquals(DriverTask.Offer(row.id, row.revision, bill, 1200), sent.single()) }
    }
}
