package com.anpfuel.app.ui.coins

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing

private val RuleSections = listOf(
    R.string.coins_rules_worth_title to R.string.coins_rules_worth,
    R.string.coins_rules_limits_title to R.string.coins_rules_limits,
    R.string.coins_rules_location_title to R.string.coins_rules_location,
    R.string.coins_rules_review_title to R.string.coins_rules_review,
    R.string.coins_rules_exchange_title to R.string.coins_rules_exchange,
    R.string.coins_rules_money_title to R.string.coins_rules_money,
    R.string.coins_rules_account_title to R.string.coins_rules_account,
)

/** The terms named by `CoinsPolicyV1.TERMS_VERSION`: another text needs another version. */
@Composable
internal fun CoinsRulesDialog(onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.coins_rules_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg)) {
                RuleSections.forEach { (title, body) ->
                    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
                        Text(
                            stringResource(title),
                            style = CoinsType.rowTitle,
                            color = MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.semantics { heading() },
                        )
                        Text(stringResource(body), style = CoinsType.support)
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.coins_rules_close)) } },
    )
}
