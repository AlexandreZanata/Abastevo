package com.anpfuel.app.ui.enterprise

import android.content.res.Configuration
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.ui.enterprise.notice.CompanyNoticePanel
import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.notice.CompanyNoticeViewState
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseSuspensionReason
import com.anpfuel.domain.enterprise.notice.CompanyNotice
import com.anpfuel.domain.enterprise.notice.CompanyNoticePage
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject
import java.time.Instant
import java.time.LocalDate
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-EMP-844: every notice says what happened and where to look, and never opens anything; synthetic data only. */
@RunWith(AndroidJUnit4::class)
class EnterpriseNoticePresentationDeviceTest {
    @get:Rule val compose = createComposeRule()
    @get:Rule(order = 1) val review = EnterpriseScreenReview(compose)
    private fun id(n: Int) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private val context = EnterpriseContextSummary(EnterprisePartition.of(id(1), "https://example.invalid", id(2)), id(102), "Transportadora Exemplo do Centro-Oeste")

    private fun render(content: @Composable () -> Unit) {
        val application = InstrumentationRegistry.getInstrumentation().targetContext
        val configuration = Configuration(application.resources.configuration).apply { setLocale(Locale.forLanguageTag("pt-BR")) }
        val localized = application.createConfigurationContext(configuration)
        compose.setContent {
            CompositionLocalProvider(LocalContext provides localized, LocalConfiguration provides configuration) { ReviewTheme(content) }
        }
    }

    private val created = Instant.parse("2026-12-20T12:00:00Z")
    private fun notice(n: Int, subject: CompanyNoticeSubject, read: Boolean = false) =
        CompanyNotice(id(n), subject, created.minusSeconds(n * 60L), if (read) created else null)
    private val open = CompanyNoticeViewState(generation = 2, epoch = 0, context = context, checkedAt = created, page = CompanyNoticePage(listOf(
        notice(11, CompanyNoticeSubject.Reimbursement(reversed = false)),
        notice(15, CompanyNoticeSubject.Decision(CompanyNoticeSubject.Decision.Record.TRIP, rejected = false)),
        notice(12, CompanyNoticeSubject.Delegation(CompanyNoticeSubject.Delegation.Role.FLEET_MANAGER, ended = false), read = true),
        notice(13, CompanyNoticeSubject.Closure(LocalDate.of(2027, 1, 31))),
        notice(14, CompanyNoticeSubject.Other),
    ), "next"))

    private fun panel(state: CompanyNoticeViewState, connected: Boolean = true): MutableList<String> {
        val taps = mutableListOf<String>()
        render { CompanyNoticePanel(state, connected, {}, { taps += "refresh $it" }, { taps += "more" }, { taps += it }, { taps += "retry" }) }
        return taps
    }
    private fun shown(text: String) = compose.onNodeWithTag("enterprise-notice-panel").performScrollToNode(hasText(text, substring = true))
    private fun reach(tag: String) = compose.onNodeWithTag("enterprise-notice-panel").performScrollToNode(hasTestTag(tag))

    @Test fun eachNoticeIsASentenceAndOnlyANewOneCanBeMarked() {
        val taps = panel(open)
        shown("A empresa registrou um pagamento para você.")
        reach("enterprise-notice-read-${id(11)}")
        compose.onNodeWithTag("enterprise-notice-read-${id(11)}").performClick()
        shown("Uma viagem sua foi devolvida.")
        shown("Você recebeu a função Gestor de frota por tempo limitado.")
        compose.onNodeWithTag("enterprise-notice-read-${id(12)}").assertDoesNotExist()
        shown("Foi pedido o encerramento da empresa")
        shown("Esta versão do app ainda não conhece este aviso.")
        assertEquals(listOf(id(11)), taps)
    }

    @Test fun aSuspensionAnInvitationAndTheFleetSayWhatHappened() {
        val fleet = CompanyNoticeSubject.Fleet.Need.entries.mapIndexed { n, need -> notice(23 + n, CompanyNoticeSubject.Fleet(need, 7)) }
        panel(open.copy(page = CompanyNoticePage(listOf(
            notice(20, CompanyNoticeSubject.Suspension(EnterpriseSuspensionReason.BILLING, ended = false)),
            notice(21, CompanyNoticeSubject.Suspension(EnterpriseSuspensionReason.OWNER_REQUEST, ended = true)),
            notice(22, CompanyNoticeSubject.InvitationLocked),
        ) + fleet, null)))
        shown("O Abastevo suspendeu a empresa. Motivo da suspensão: cobrança.")
        shown("A suspensão da empresa terminou.")
        shown("Um convite que você enviou foi cancelado depois de cinco códigos errados.")
        shown("Veículos ou equipamentos de terceiros que chegaram ao término previsto: 7.")
        shown("Manutenções preventivas que venceram: 7.")
        shown("sem leitura do medidor além do prazo da empresa: 7.")
    }

    @Test fun theListOfNewNoticesIsAskedAgainFromTheServer() {
        val taps = panel(open)
        reach("enterprise-notice-unread")
        compose.onNodeWithTag("enterprise-notice-unread").assertIsOff().performClick()
        reach("enterprise-notice-more")
        compose.onNodeWithTag("enterprise-notice-more").performClick()
        assertEquals(listOf("refresh true", "more"), taps)
    }

    @Test fun anUnconfirmedMarkIsSaidAndCanBeRepeated() {
        val taps = panel(open.copy(unconfirmed = id(11), error = EnterpriseAccessError.UNAVAILABLE))
        shown("O servidor não confirmou o aviso como lido.")
        reach("enterprise-notice-read-${id(11)}")
        compose.onNodeWithTag("enterprise-notice-read-${id(11)}").assertTextEquals("Confirmar como lido de novo").performClick()
        assertEquals(listOf(id(11)), taps)
    }

    @Test fun withoutInternetTheListKeepsItsTimeAndNothingCanBeMarked() {
        panel(open, connected = false)
        shown("Sem conexão. Estes avisos são da última consulta.")
        reach("enterprise-notice-read-${id(11)}")
        compose.onNodeWithTag("enterprise-notice-read-${id(11)}").assertIsNotEnabled()
    }

    @Test fun aDenialShowsNoNoticeAndOffersANewOpening() {
        val taps = panel(CompanyNoticeViewState(generation = 1, error = EnterpriseAccessError.ACCESS_DENIED))
        shown("Você não tem acesso aos avisos desta empresa.")
        compose.onNodeWithTag("enterprise-notice-refresh").performClick()
        compose.onNodeWithTag("enterprise-notice-unread").assertDoesNotExist()
        assertEquals(listOf("retry"), taps)
    }
}
