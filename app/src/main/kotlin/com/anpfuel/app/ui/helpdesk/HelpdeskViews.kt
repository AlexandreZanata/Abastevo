@file:OptIn(ExperimentalMaterial3Api::class)

package com.anpfuel.app.ui.helpdesk

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.AbastevoSelectionDefaults
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.helpdesk.HelpdeskView
import com.anpfuel.domain.helpdesk.HelpdeskViewStore
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** The chosen view, shared by the three helpdesk screens and remembered on the device. */
@Singleton
class HelpdeskViewChoice @Inject constructor(private val store: HelpdeskViewStore) {

    private val _view = MutableStateFlow(store.load())
    val view: StateFlow<HelpdeskView> = _view.asStateFlow()

    fun choose(view: HelpdeskView) {
        if (view == _view.value) return
        store.save(view)
        _view.value = view
    }
}

/**
 * The switch of a helpdesk screen. It only changes how things are drawn: drafts, files and what was
 * read stay where they are.
 */
@HiltViewModel
class HelpdeskViewSwitchViewModel @Inject constructor(private val choice: HelpdeskViewChoice) : ViewModel() {
    val view: StateFlow<HelpdeskView> = choice.view

    fun choose(view: HelpdeskView) = choice.choose(view)
}

private fun viewText(view: HelpdeskView): Int = when (view) {
    HelpdeskView.CONVERSA -> R.string.helpdesk_view_conversation
    HelpdeskView.PROTOCOLO -> R.string.helpdesk_view_protocol
}

/** `Conversa | Protocolo`, under the top bar. */
@Composable
internal fun HelpdeskViewSwitch(view: HelpdeskView, onChoose: (HelpdeskView) -> Unit, modifier: Modifier = Modifier) {
    Surface(color = MaterialTheme.colorScheme.surface, modifier = modifier.fillMaxWidth()) {
        Column {
            SingleChoiceSegmentedButtonRow(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = AbastevoSpacing.screenGutter, vertical = 6.dp)
                    .testTag("helpdesk-view-switch"),
            ) {
                HelpdeskView.entries.forEachIndexed { index, entry ->
                    SegmentedButton(
                        selected = entry == view,
                        onClick = { onChoose(entry) },
                        shape = SegmentedButtonDefaults.itemShape(index = index, count = HelpdeskView.entries.size),
                        colors = AbastevoSelectionDefaults.segmentedButtonColors(),
                        icon = {},
                        modifier = Modifier
                            .heightIn(min = AbastevoSpacing.controlMinHeight)
                            .testTag("helpdesk-view-${entry.name}"),
                        label = { Text(stringResource(viewText(entry))) },
                    )
                }
            }
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
        }
    }
}
