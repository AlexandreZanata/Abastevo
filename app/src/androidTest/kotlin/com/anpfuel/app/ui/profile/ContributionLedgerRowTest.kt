package com.anpfuel.app.ui.profile

import androidx.compose.foundation.layout.Column
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.usecase.contribution.OwnedContributionStatus
import com.anpfuel.domain.contribution.ContributionState
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-C07: a sent contribution shows its status as a label and cancels from an icon. */
@RunWith(AndroidJUnit4::class)
class ContributionLedgerRowTest {
    @get:Rule val compose = createComposeRule()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext

    @Test fun statusIsALabelAndCancelIsAnIcon() {
        var cancels = 0
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                ContributionLedgerRow(
                    OwnedContributionStatus("cmd-1", 1, 2, ContributionState.Queued(retryable = true), fuelProduct = FuelProduct.GASOLINE_REGULAR, canCancel = true),
                    onCancel = { cancels++ },
                )
            }
        }
        val status = context.getString(R.string.profile_contributions_state_retrying)
        compose.onNodeWithText(status).assertIsDisplayed()
        compose.onNode(hasText(status) and hasClickAction()).assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.profile_contributions_cancel)).assertDoesNotExist()
        compose.onNodeWithContentDescription(context.getString(R.string.profile_contributions_cancel))
            .assertHasClickAction()
            .performClick()
        compose.runOnIdle { assertEquals(1, cancels) }
    }

    @Test fun aCancelledContributionHasNothingToCancel() {
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                ContributionLedgerRow(OwnedContributionStatus("cmd-2", 1, 1, null), onCancel = {})
            }
        }
        compose.onNodeWithText(context.getString(R.string.profile_contributions_state_cancelled)).assertIsDisplayed()
        compose.onNodeWithContentDescription(context.getString(R.string.profile_contributions_cancel)).assertDoesNotExist()
    }

    @Test fun aContributionThatCannotBeCancelledOffersNoCancel() {
        val beyondCancel = listOf(
            OwnedContributionStatus("cmd-9", 1, 1, ContributionState.Pending),
            OwnedContributionStatus("cmd-10", 1, 1, ContributionState.Accepted),
            OwnedContributionStatus("cmd-11", 1, 1, ContributionState.Disputed),
            OwnedContributionStatus("cmd-12", 1, 1, ContributionState.Rejected, "contribution.rejected"),
            // Leased by the sender right now: still "queued" for the driver, but a cancel would be refused.
            OwnedContributionStatus("cmd-13", 1, 1, ContributionState.Queued(retryable = false)),
        )
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                Column { beyondCancel.forEach { ContributionLedgerRow(it, onCancel = {}) } }
            }
        }
        compose.onAllNodesWithContentDescription(context.getString(R.string.profile_contributions_cancel)).assertCountEquals(0)
    }

    @Test fun everyOutcomeIsReadableAndNoInternalNameIsShown() {
        val outcomes = listOf(
            OwnedContributionStatus("cmd-3", 1, 1, ContributionState.Pending),
            OwnedContributionStatus("cmd-4", 1, 1, ContributionState.Accepted),
            OwnedContributionStatus("cmd-5", 1, 1, ContributionState.Disputed),
            OwnedContributionStatus("cmd-6", 1, 1, ContributionState.Rejected, "contribution.rejected"),
            OwnedContributionStatus("cmd-7", 1, 1, ContributionState.Rejected, "contribution.photo-rejected"),
            OwnedContributionStatus("cmd-8", 1, 1, ContributionState.Rejected, "contribution.photo-expired"),
        )
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                Column { outcomes.forEach { ContributionLedgerRow(it, onCancel = {}) } }
            }
        }
        listOf("Pending", "Accepted", "Disputed", "Rejected").forEach { name ->
            compose.onAllNodesWithText(name).assertCountEquals(0)
        }
        compose.onAllNodes(hasText("contribution.", substring = true)).assertCountEquals(0)
        listOf(
            R.string.capture_refused_check,
            R.string.capture_refused_photo_rejected,
            R.string.capture_refused_photo_expired,
        ).forEach { advice -> compose.onAllNodesWithText(context.getString(advice)).assertCountEquals(1) }
    }
}
