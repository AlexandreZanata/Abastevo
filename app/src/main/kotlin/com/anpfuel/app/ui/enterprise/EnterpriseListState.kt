package com.anpfuel.app.ui.enterprise

import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue

/**
 * Company screens state the result of an action at their top. A new step, record or result scrolls there, so a person who
 * acted at the end of a long screen (small phone, large text) still sees what happened. Other changes keep the position.
 */
@Composable
internal fun rememberStepListState(vararg step: Any?): LazyListState {
    val list = rememberLazyListState()
    val current = step.toList()
    var seen by remember { mutableStateOf(current) }
    LaunchedEffect(current) {
        val before = seen
        seen = current
        // A cleared result (null, false) is the start of the next action and moves nothing.
        if (current.indices.any { current[it] != before.getOrNull(it) && current[it] != null && current[it] != false }) list.scrollToItem(0)
    }
    return list
}
