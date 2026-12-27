package com.anpfuel.app.ui

import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.text.AnnotatedString

/**
 * Fills a field without focusing it. With a focused field the keyboard opens some frames later, and the
 * list then scrolls back to the field while the test already looks for a row further down.
 */
internal fun SemanticsNodeInteraction.typeWithoutKeyboard(value: String) =
    performSemanticsAction(SemanticsActions.SetText) { it(AnnotatedString(value)) }
