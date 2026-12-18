package com.anpfuel.app.ui.profile

import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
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
                    OwnedContributionStatus("cmd-1", 1, 2, ContributionState.Queued(retryable = true), fuelProduct = FuelProduct.GASOLINE_REGULAR),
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
}
