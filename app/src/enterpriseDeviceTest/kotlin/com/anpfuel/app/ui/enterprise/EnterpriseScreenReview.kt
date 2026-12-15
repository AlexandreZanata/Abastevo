package com.anpfuel.app.ui.enterprise

import android.content.res.Configuration
import android.graphics.Bitmap
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.junit4.ComposeContentTestRule
import androidx.compose.ui.text.TextLayoutResult
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.ui.theme.AnpFuelTheme
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.rules.TestWatcher
import org.junit.runner.Description
import org.junit.runners.model.Statement

/** The product theme for company presentation tests; it follows the emulator's night mode. */
@Composable
internal fun ReviewTheme(content: @Composable () -> Unit) = AnpFuelTheme(
    darkTheme = LocalConfiguration.current.uiMode and Configuration.UI_MODE_NIGHT_MASK == Configuration.UI_MODE_NIGHT_YES, content = content)

/**
 * Looks at the screen each passing presentation test leaves behind: every action has a name and a 48 dp target, no text is
 * cut and no two texts overlap. The emulator's size, font scale and night mode apply, so one suite covers phone, tablet and
 * large text. Optional enterpriseCaptures=1 also keeps a PNG of the synthetic screen in the app's private files.
 */
class EnterpriseScreenReview(private val compose: ComposeContentTestRule) : TestWatcher() {
    override fun apply(base: Statement, description: Description): Statement = object : Statement() {
        override fun evaluate() {
            base.evaluate()
            compose.waitForIdle()
            val screens = compose.onAllNodes(isRoot()).fetchSemanticsNodes(atLeastOneRootRequired = false)
            val plain = compose.onAllNodes(isRoot(), useUnmergedTree = true).fetchSemanticsNodes(atLeastOneRootRequired = false)
            if (InstrumentationRegistry.getArguments().getString("enterpriseCaptures") == "1") screens.indices.filter { screens[it].size.height > 0 && screens[it].size.width > 0 }.forEach { index ->
                save(compose.onAllNodes(isRoot())[index], "${description.testClass.simpleName}.${description.methodName}" + if (index == 0) "" else "-$index")
            }
            assertEquals("${description.methodName} left a screen with problems", emptyList<String>(),
                (screens.flatMap(::actions) + plain.flatMap(::texts)).distinct())
        }
    }

    private fun save(node: SemanticsNodeInteraction, name: String) {
        val folder = File(InstrumentationRegistry.getInstrumentation().targetContext.filesDir, "enterprise-review").apply { mkdirs() }
        File(folder, "$name.png").outputStream().use { node.captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun SemanticsNode.all(): List<SemanticsNode> = listOf(this) + children.flatMap { it.all() }
    private fun SemanticsNode.words(): String = (config.getOrNull(SemanticsProperties.Text).orEmpty().map { it.text } +
        config.getOrNull(SemanticsProperties.ContentDescription).orEmpty() + listOfNotNull(config.getOrNull(SemanticsProperties.EditableText)?.text)).joinToString(" ").trim()
    private fun SemanticsNode.label() = config.getOrNull(SemanticsProperties.TestTag) ?: "\"${words().take(40)}\""

    // A recycled list row stays in the tree without being placed on screen.
    private fun actions(root: SemanticsNode): List<String> {
        val minimum = 48 * root.layoutInfo.density.density - 1
        return root.all().filter { it.layoutInfo.isPlaced && SemanticsActions.OnClick in it.config && SemanticsProperties.Disabled !in it.config }.mapNotNull { node ->
            val target = node.touchBoundsInRoot
            // A row at the edge of a scrolling list is only partly laid out on screen.
            val whole = node.boundsInRoot.height >= node.size.height - 1 && node.boundsInRoot.width >= node.size.width - 1
            when {
                node.words().isEmpty() -> "no name: ${node.label()}"
                whole && (target.height < minimum || target.width < minimum) -> "small target: ${node.label()} ${target.width}x${target.height}px"
                else -> null
            }
        }
    }

    private fun texts(root: SemanticsNode): List<String> {
        val found = mutableListOf<String>()
        val shown = root.all().filter { it.layoutInfo.isPlaced && SemanticsProperties.Text in it.config && it.boundsInRoot.height > 1 && it.boundsInRoot.width > 1 }
        for (node in shown) {
            val layouts = mutableListOf<TextLayoutResult>()
            node.config.getOrNull(SemanticsActions.GetTextLayoutResult)?.action?.invoke(layouts)
            val layout = layouts.firstOrNull() ?: continue
            // The paragraph keeps the whole available width, so only its own lines and height tell whether text was cut.
            val cut = layout.didOverflowHeight || (0 until layout.lineCount).any { layout.isLineEllipsized(it) || layout.getLineRight(it) - layout.getLineLeft(it) > layout.size.width + 1 }
            if (cut) found += "cut text: \"${node.words().take(60)}\""
        }
        for ((index, first) in shown.withIndex()) for (second in shown.drop(index + 1)) {
            val shared = first.boundsInRoot.intersect(second.boundsInRoot)
            if (shared.width > 2 && shared.height > 2) found += "overlap: \"${first.words().take(30)}\" and \"${second.words().take(30)}\""
        }
        return found
    }
}
