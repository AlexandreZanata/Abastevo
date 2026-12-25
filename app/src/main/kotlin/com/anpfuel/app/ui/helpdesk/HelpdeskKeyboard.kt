@file:OptIn(ExperimentalFoundationApi::class, ExperimentalLayoutApi::class)

package com.anpfuel.app.ui.helpdesk

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.anpfuel.app.ui.theme.AbastevoStatusBarBand

/** Under this screen height, in dp, an open keyboard leaves no room for the bars: a phone on its side. */
private const val SHORT_SCREEN = 480

internal fun shortScreen(heightDp: Int): Boolean = heightDp < SHORT_SCREEN

@Composable
internal fun keyboardLeavesNoRoom(): Boolean =
    WindowInsets.isImeVisible && shortScreen(LocalConfiguration.current.screenHeightDp)

/**
 * The top bar and the view switch. Where the keyboard leaves no room, only the band of the status bar
 * stays, so that the field being written in and what sends it are seen.
 */
@Composable
internal fun HelpdeskBars(bars: @Composable () -> Unit) {
    if (keyboardLeavesNoRoom()) AbastevoStatusBarBand() else Column { bars() }
}

/** The lines the composer of the Conversa view shows before it scrolls inside. */
internal fun composerLines(largeText: Boolean, short: Boolean): Int = when {
    largeText && short -> 1
    largeText || short -> 2
    else -> 3
}

/**
 * The lines of a field of the Protocolo view. It scrolls inside from the last one on, so that what is
 * being written does not grow below the keyboard or the buttons.
 */
internal fun protocolLines(largeText: Boolean, short: Boolean): IntRange = when {
    short -> if (largeText) 1..1 else 1..2
    largeText -> 2..3
    else -> 3..5
}

/**
 * Closing and sending stay at the bottom of a protocol, except where so little [room] is left, by the
 * keyboard or by large text on a low screen, that they would take that of the reply field: there they
 * follow it.
 */
internal fun protocolActionsPinned(room: Dp, keyboard: Boolean, largeText: Boolean): Boolean =
    (!keyboard && !largeText) || room >= if (largeText) 360.dp else 240.dp

/**
 * Opening a protocol, under the note of what is sent along, stays at the bottom while there is [room].
 * Large text makes the two several times taller: there the room is asked for in proportion, and on a
 * phone they scroll with the form.
 */
internal fun protocolSubmitPinned(room: Dp, largeText: Boolean, fontScale: Float): Boolean =
    room >= 520.dp * if (largeText) fontScale else 1f

/**
 * For a field in a list, which does not follow one that grows: the field asks to be seen while it is
 * written in, also after the keyboard took part of the room.
 */
@Composable
internal fun keptInView(text: String): Modifier {
    val requester = remember { BringIntoViewRequester() }
    var focused by remember { mutableStateOf(false) }
    var height by remember { mutableIntStateOf(0) }
    val keyboard = WindowInsets.ime.getBottom(LocalDensity.current)
    var before by remember { mutableIntStateOf(0) }
    LaunchedEffect(focused, text, height, keyboard) {
        // Not while the keyboard leaves: the person may have scrolled away to read.
        val leaving = keyboard < before
        before = keyboard
        if (!focused || leaving) return@LaunchedEffect
        // One frame, so that the height of the field and the room left are the ones measured.
        withFrameNanos {}
        requester.bringIntoView()
    }
    return Modifier
        .bringIntoViewRequester(requester)
        .onFocusChanged { focused = it.hasFocus }
        .onSizeChanged { height = it.height }
}

/** Brings what it marks on screen each time [shown] becomes something new. */
@Composable
internal fun broughtIntoView(shown: Any?): Modifier {
    val requester = remember { BringIntoViewRequester() }
    LaunchedEffect(shown) {
        if (shown == null) return@LaunchedEffect
        // One frame, so that what appeared is measured.
        withFrameNanos {}
        requester.bringIntoView()
    }
    return Modifier.bringIntoViewRequester(requester)
}
