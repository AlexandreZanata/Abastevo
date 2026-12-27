package com.anpfuel.app.ui.enterprise

import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.ui.enterprise.notice.CompanyNoticePanel
import com.anpfuel.app.ui.enterprise.notice.CompanyNoticesHomeCard
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.notice.CompanyNoticeViewState
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.notice.CompanyNotice
import com.anpfuel.domain.enterprise.notice.CompanyNoticePage
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision
import com.anpfuel.domain.enterprise.notice.ReturnedPage
import com.anpfuel.domain.enterprise.notice.ReturnedRecord
import com.anpfuel.domain.enterprise.notice.ReturnedReview
import com.anpfuel.domain.enterprise.notice.UnreadNotices
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** BUC-EMP-425A: synthetic membership, no sign-in or company service. */
@RunWith(AndroidJUnit4::class)
class CompanyReturnsDeviceTest {
    @get:Rule val compose = createComposeRule()
    private fun id(n: Int) = "7e000000-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun company(n: Int) = EnterpriseContextSummary(
        EnterprisePartition.of(id(1), "https://api.example.invalid", id(n)), id(n + 100), "Synthetic company $n", id(n + 200))
    private val created = Instant.parse("2026-12-20T12:00:00Z")
    private val row = ReturnedRecord(id(9), created, "Synthetic reason")

    private fun reach(tag: String) {
        compose.onNodeWithTag("enterprise-notice-panel").performScrollToNode(hasTestTag(tag))
    }

    @Test fun aReturnedDecisionOpensOnlyOnTapAndLeavesWithItsMembership() {
        val open = CompanyNoticeViewState(context = company(10), unread = UnreadNotices(99, true),
            page = CompanyNoticePage(listOf(
                CompanyNotice(id(3), Decision(Decision.Record.TRIP, rejected = false), created, null),
            ), null))
        val state = mutableStateOf(open)
        val taps = mutableListOf<String>()
        compose.setContent {
            CompanyNoticePanel(state.value, connected = true, onBack = {}, onRefresh = {}, onMore = {},
                onRead = { taps += "mark" }, onRetry = {}, returnsEnabled = true,
                onReturns = { kind, notice, more ->
                    assertEquals(Decision.Record.TRIP, kind)
                    assertEquals(false, more)
                    taps += requireNotNull(notice)
                    state.value = open.copy(returned = ReturnedPage(kind, listOf(row), null), review = ReturnedReview(row, 2))
                })
        }
        reach("enterprise-notice-count")
        compose.onNodeWithTag("enterprise-notice-count").assertTextContains("99+", substring = true)
        reach("enterprise-notice-open-return")
        compose.runOnIdle { assertEquals(emptyList<String>(), taps) }
        compose.onNodeWithTag("enterprise-notice-open-return").performClick()
        reach("enterprise-return-revision")
        compose.onNodeWithText(row.reason, substring = true).assertExists()
        compose.runOnIdle {
            assertEquals(listOf(id(3)), taps)
            state.value = CompanyNoticeViewState(context = company(20))
        }
        compose.onNodeWithText(row.reason, substring = true).assertDoesNotExist()
        compose.onNodeWithTag("enterprise-return-revision").assertDoesNotExist()
        compose.onNodeWithTag("enterprise-notice-count").assertDoesNotExist()
    }

    @Test fun menuShowsACappedCountAndNoZero() {
        val unread = mutableStateOf(UnreadNotices(99, true))
        compose.setContent { CompanyNoticesHomeCard(onOpen = {}, unread = unread.value.label) }
        compose.onNodeWithTag("enterprise-notices-open-badge", useUnmergedTree = true).assertTextContains("99+", substring = true)
        compose.runOnIdle { unread.value = UnreadNotices(0, false) }
        compose.onNodeWithTag("enterprise-notices-open-badge", useUnmergedTree = true).assertDoesNotExist()
    }
}
