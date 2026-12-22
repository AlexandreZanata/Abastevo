package com.anpfuel.app.ui.enterprise

import android.content.res.Configuration
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.auth.SignOutDialog
import com.anpfuel.app.ui.auth.SignOutQuestion
import com.anpfuel.app.ui.enterprise.expense.OwnReimbursementPanel
import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.expense.OwnReimbursementViewState
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.expense.OwnReimbursement
import com.anpfuel.domain.enterprise.expense.OwnReimbursementPage
import java.math.BigInteger
import java.time.Instant
import java.time.LocalDate
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** What the company owes the member, the question before a sign out and the counts in the choice of company; synthetic data only. */
@RunWith(AndroidJUnit4::class)
class EnterpriseMemberFollowUpPresentationDeviceTest {
    @get:Rule val compose = createComposeRule()
    @get:Rule(order = 1) val review = EnterpriseScreenReview(compose)
    private fun id(n: Int) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun company(n: Int, name: String) = EnterpriseContextSummary(EnterprisePartition.of(id(1), "https://example.invalid", id(n)), id(n + 100), name)
    private val context = company(2, "Transportadora Exemplo do Centro-Oeste")

    private fun render(content: @Composable () -> Unit) {
        val application = InstrumentationRegistry.getInstrumentation().targetContext
        val configuration = Configuration(application.resources.configuration).apply { setLocale(Locale.forLanguageTag("pt-BR")) }
        val localized = application.createConfigurationContext(configuration)
        compose.setContent {
            CompositionLocalProvider(LocalContext provides localized, LocalConfiguration provides configuration) { ReviewTheme(content) }
        }
    }

    private fun cost(n: Int, category: String, due: Long, paid: Long) = OwnReimbursement(id(n), category, LocalDate.of(2026, 11, n), 3, due, paid)
    private val open = OwnReimbursementViewState(generation = 2, epoch = 0, context = context, checkedAt = Instant.parse("2026-11-20T12:00:00Z"),
        page = OwnReimbursementPage(listOf(cost(11, "TOLL", 1_250, 0), cost(12, "FUEL", 125_000, 50_000)), 2, BigInteger.valueOf(76_250), "next"))

    private fun reimbursements(initial: OwnReimbursementViewState, connected: Boolean = true): (OwnReimbursementViewState) -> Unit {
        var state by mutableStateOf(initial)
        render { OwnReimbursementPanel(state, connected, {}, {}, {}, {}) }
        return { state = it }
    }
    private fun shown(text: String) = compose.onNodeWithTag("enterprise-reimbursement-panel").performScrollToNode(hasText(text, substring = true))

    // B-BR-EMP-780.
    @Test fun theOpenAmountAndEachPaidPartAreShownInReais() {
        reimbursements(open)
        for (text in listOf("R$\u00A0762,50", "R$\u00A012,50", "R$\u00A01250,00", "R$\u00A0500,00", "R$\u00A0750,00")) shown(text)
    }

    @Test fun anAnswerFromBeforeStaysMarkedWithItsTimeWithoutInternet() {
        reimbursements(open, connected = false)
        shown("Sem conexão. Estes valores são da última consulta.")
        shown("R$\u00A0762,50")
    }

    @Test fun nothingOpenIsSaidOnlyAfterAnAnswer() {
        val update = reimbursements(OwnReimbursementViewState(generation = 1, epoch = 0, context = context, busy = true))
        compose.onAllNodesWithText("R$", substring = true).assertCountEquals(0)
        update(open.copy(page = OwnReimbursementPage(emptyList(), 0, BigInteger.ZERO, null)))
        shown("Não há nada a receber agora.")
    }

    @Test fun aPaidCostThatWasCancelledShowsWhatTheMemberGivesBack() {
        reimbursements(open.copy(history = true, page = OwnReimbursementPage(listOf(cost(13, "TOLL", 0, 1_250), cost(14, "PARKING", 4_000, 4_000)), 0,
            BigInteger.ZERO, null)))
        shown("R$\u00A012,50")
    }

    @Test fun aFailedReadShowsNoAmount() {
        reimbursements(OwnReimbursementViewState(generation = 1, epoch = 0, context = context, error = EnterpriseAccessError.UNAVAILABLE))
        compose.onAllNodesWithText("R$", substring = true).assertCountEquals(0)
    }

    private fun question(stage: SignOutQuestion.Stage = SignOutQuestion.Stage.WORK, records: Int = 3, photos: Int = 2, unchecked: Boolean = false,
        online: Boolean = true) = SignOutQuestion(stage, records, photos, 3_400_000L * (records + photos), unchecked, online)
    private fun dialog(question: SignOutQuestion): MutableList<String> {
        val taps = mutableListOf<String>()
        render { SignOutDialog(question, { taps += "send" }, { taps += "leave" }, { taps += "cancel" }) }
        return taps
    }

    // A dialog is a window of its own and follows the language of the device, not the localized test context.
    private fun text(resource: Int, vararg values: Any) = InstrumentationRegistry.getInstrumentation().targetContext.getString(resource, *values)

    // B-BR-EMP-783.
    @Test fun unsentWorkOffersToSendKeepOrStay() {
        val taps = dialog(question())
        compose.onNodeWithText(text(R.string.sign_out_records, 3)).assertExists()
        compose.onNodeWithText(text(R.string.sign_out_photos, 2)).assertExists()
        compose.onNodeWithText(text(R.string.sign_out_loss_copy)).assertExists()
        for (action in listOf("send", "leave", "cancel")) compose.onNodeWithTag("sign-out-$action").performScrollTo().assertIsEnabled().performClick()
        assertEquals(listOf("send", "leave", "cancel"), taps)
    }

    @Test fun withoutInternetTheWorkCanOnlyBeKept() {
        dialog(question(photos = 0, online = false))
        compose.onNodeWithTag("sign-out-send").assertIsNotEnabled()
        compose.onNodeWithTag("sign-out-offline").assertExists()
        compose.onNodeWithTag("sign-out-leave").assertIsEnabled()
    }

    @Test fun duringASendOnlyStayingIsPossible() {
        dialog(question().copy(sending = true))
        compose.onNodeWithTag("sign-out-send").assertIsNotEnabled().assertTextEquals(text(R.string.sign_out_sending))
        compose.onNodeWithTag("sign-out-leave").assertIsNotEnabled()
        compose.onNodeWithTag("sign-out-cancel").assertIsEnabled()
    }

    @Test fun whatStayedAfterASendIsSaid() {
        dialog(question(records = 1, photos = 0, unchecked = true).copy(sendIncomplete = true))
        compose.onNodeWithTag("sign-out-incomplete").assertExists()
        compose.onNodeWithTag("sign-out-unchecked").assertExists()
    }

    @Test fun workThatCouldNotBeCheckedIsNeverShownAsZero() {
        dialog(question(records = 0, photos = 0, unchecked = true))
        compose.onNodeWithTag("sign-out-unchecked").assertExists()
        compose.onNodeWithTag("sign-out-send").assertDoesNotExist()
        compose.onNodeWithTag("sign-out-count").assertDoesNotExist()
    }

    // B-BR-EMP-784.
    @Test fun aRunningTripAsksFirstAndStillLetsTheDriverLeave() {
        val taps = dialog(question(stage = SignOutQuestion.Stage.TRIP))
        compose.onNodeWithTag("sign-out-send").assertDoesNotExist()
        compose.onNodeWithTag("sign-out-leave").performScrollTo().assertIsEnabled().performClick()
        assertEquals(listOf("leave"), taps)
    }

    // B-BR-EMP-785.
    @Test fun eachCompanyInTheChoiceShowsOnlyItsOwnWaitingItems() {
        render {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                ContextOption(context, enabled = true, onSelect = {}, waiting = 5)
                ContextOption(company(3, "Agropecuária Modelo"), enabled = true, onSelect = {})
            }
        }
        compose.onAllNodesWithTag("enterprise-context-waiting").assertCountEquals(1)
        compose.onNodeWithTag("enterprise-context-waiting").assertTextEquals("Ainda não enviados deste aparelho: 5")
    }
}
