package com.anpfuel.app.ui.coins

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.privacy.PrivacyDocumentLinks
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

/** Opens the complete terms on the site; [message] says the address when the phone has no browser. */
internal class CoinsTermsLink(val message: String?, val open: () -> Unit)

@Composable
internal fun rememberCoinsTermsLink(): CoinsTermsLink {
    val browser = LocalUriHandler.current
    var failed by rememberSaveable { mutableStateOf(false) }
    return CoinsTermsLink(if (failed) stringResource(R.string.privacy_document_open_failed, PrivacyDocumentLinks.COINS_TERMS) else null) {
        failed = try {
            browser.openUri(PrivacyDocumentLinks.COINS_TERMS)
            false
        } catch (_: IllegalArgumentException) {
            // Android UriHandler reports an absent browser with this exception.
            true
        }
    }
}

/** A summary of the terms named by `CoinsPolicyV1.TERMS_VERSION`: another text needs another version. */
@Composable
internal fun CoinsRulesDialog(onDismiss: () -> Unit) {
    val terms = rememberCoinsTermsLink()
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
                terms.message?.let {
                    Text(it, style = CoinsType.support, color = MaterialTheme.colorScheme.error, modifier = Modifier.liveRegionSemantics())
                }
            }
        },
        dismissButton = { TextButton(onClick = terms.open) { Text(stringResource(R.string.coins_terms)) } },
        confirmButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.coins_rules_close)) } },
    )
}
