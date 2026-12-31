package com.anpfuel.app.games

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.SourceSans3FontFamily
import com.anpfuel.domain.games.GameTableFit
import kotlin.math.roundToInt
import kotlinx.coroutines.delay

/** Lettering of the games, like the hand-painted signs of trucks. Titles, plates and cards only, never running text. */
internal val SignFontFamily = FontFamily(
    Font(R.font.texgyrebonum_bold, FontWeight.Bold),
    Font(R.font.texgyrebonum_bolditalic, FontWeight.Bold, FontStyle.Italic),
)

/** Titles have no ligatures: the one of "fi" takes the dot of the i away. */
internal val SignStyle = TextStyle(
    fontFamily = SignFontFamily, fontWeight = FontWeight.Bold, fontStyle = FontStyle.Italic, fontFeatureSettings = "liga 0", textAlign = TextAlign.Center,
)

internal object GameColors {
    val Cream = Color(0xFFF7EBCF)
    val Text = Color(0xFFFFE9C9)
    val Ink = Color(0xFF14110F)
    val Yellow = Color(0xFFF4B223)

    /** What the player can touch now, a hint and the last move. */
    val Mark = Color(0xFF4ADE80)
    val MarkEdge = Color(0xFF04150D)
}

/** CSS `radial-gradient(120% 80% at 30% 0)` of the pictures: a soft light from the top left. */
internal fun tableLight(vararg stops: Pair<Float, Color>): Brush = object : androidx.compose.ui.graphics.ShaderBrush() {
    override fun createShader(size: androidx.compose.ui.geometry.Size) =
        androidx.compose.ui.graphics.RadialGradientShader(
            center = Offset(size.width * 0.3f, 0f),
            radius = maxOf(size.width * 1.2f, size.height * 0.8f).coerceAtLeast(1f),
            colors = stops.map { it.second },
            colorStops = stops.map { it.first },
        )
}

/**
 * B-BR-GAME-07: the table of a game, as large as its room. Inside [content] one dp and one sp are one unit of the
 * drawing, 412 units wide, whatever the screen and the font size of the phone, so every number comes from the shared
 * rules. The drawing stands in the middle, but a page that begins at the top keeps up to [below] units of spare room
 * under it.
 */
@Composable
internal fun GameTable(
    title: Float,
    board: Float,
    modifier: Modifier = Modifier,
    below: Float = 0f,
    content: @Composable GameTableScope.() -> Unit,
) {
    BoxWithConstraints(modifier.fillMaxSize().clipToBounds(), contentAlignment = Alignment.Center) {
        val fit = GameTableFit.of(maxWidth.value, maxHeight.value, title, board)
        val scale = fit.scale.coerceAtLeast(0.01f)
        val height = if (fit.showsTitle) title + board else board
        val spare = maxHeight.value / scale - height
        CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density * scale, 1f)) {
            Box(Modifier.offset(y = -spare.coerceIn(0f, below).dp / 2).requiredSize(GameTableFit.WIDTH.dp, height.dp)) {
                GameTableScope(this, if (fit.showsTitle) 0f else title, fit.showsTitle).content()
            }
        }
    }
}

/** [top] is the first row of the drawing that is on the screen: 0, or the height of the title that left. */
internal class GameTableScope(box: BoxScope, val top: Float, val showsTitle: Boolean) : BoxScope by box {
    /** A place in units of the drawing. */
    fun Modifier.at(x: Float, y: Float, width: Float, height: Float): Modifier =
        offset(x.dp, (y - top).dp).size(width.dp, height.dp)

    @Composable
    fun Sprite(picture: Int, x: Float, y: Float, width: Float, height: Float, modifier: Modifier = Modifier) {
        Image(painterResource(picture), null, modifier.at(x, y, width, height), contentScale = ContentScale.FillBounds)
    }

    /** The big lettering. It leaves when the screen is short; the line of instruction stays. */
    @Composable
    fun GameHeading(text: String, y: Float, height: Float, size: Float, edge: Color, width: Float = GameTableFit.WIDTH) {
        if (!showsTitle) return
        val style = SignStyle.copy(letterSpacing = (-0.5).sp)
        val x = (GameTableFit.WIDTH - width) / 2
        FittedText(
            text, style.copy(color = edge, shadow = Shadow(Color(0x66000000), Offset(0f, px(3f)), px(8f))),
            size, Modifier.at(x, y + 2, width, height).clearAndSetSemantics {},
        )
        FittedText(text, style.copy(color = GameColors.Cream), size, Modifier.at(x, y, width, height).semantics { heading() })
    }

    /** One line that says what happens or what to do now. */
    @Composable
    fun GameStatus(
        text: String,
        y: Float,
        height: Float = 24f,
        size: Float = 17.5f,
        color: Color = GameColors.Text,
        weight: FontWeight = FontWeight.SemiBold,
        modifier: Modifier = Modifier,
    ) {
        val style = TextStyle(fontFamily = SourceSans3FontFamily, fontWeight = weight, color = color, textAlign = TextAlign.Center)
        FittedText(text, style, size, modifier.at(12f, y, GameTableFit.WIDTH - 24, height))
    }

    @Composable
    fun px(units: Float): Float = with(LocalDensity.current) { units.dp.toPx() }
}

/** One line that gets smaller until it fits: the words are longer in some languages. */
@Composable
internal fun FittedText(text: String, style: TextStyle, size: Float, modifier: Modifier = Modifier, alignment: Alignment = Alignment.Center) {
    Box(modifier, contentAlignment = alignment) {
        Text(text, Modifier.shrinksToFit(0.5f), style = style.copy(fontSize = size.sp), maxLines = 1, softWrap = false)
    }
}

/**
 * Makes a text smaller around its middle until its line fits, or only its longest word when it may break [byWords],
 * but not under the part [least] of its size.
 */
internal fun Modifier.shrinksToFit(least: Float, byWords: Boolean = false): Modifier = layout { text, room ->
    val needs = if (byWords) text.minIntrinsicWidth(Constraints.Infinity) else text.maxIntrinsicWidth(Constraints.Infinity)
    val part = if (needs <= room.maxWidth) 1f else maxOf(least, room.maxWidth / needs.toFloat())
    val whole = text.measure(Constraints(maxWidth = maxOf(needs, room.maxWidth)))
    layout((whole.width * part).roundToInt(), whole.height) {
        whole.placeWithLayer(0, 0) {
            transformOrigin = TransformOrigin(0f, 0.5f)
            scaleX = part
            scaleY = part
        }
    }
}

/** What stands over the table at the end of a game or in a pause. TalkBack speaks its [title] when it comes. */
@Composable
internal fun GamePanel(title: String, text: String, record: Boolean = false, spoken: String? = null, buttons: @Composable ColumnScope.() -> Unit) {
    BoxWithConstraints(
        // The table under it gets no touches.
        Modifier.fillMaxSize().background(Color(0x99000000)).pointerInput(Unit) {},
        contentAlignment = Alignment.Center,
    ) {
        // On a small phone lying down the first button stays in view.
        val isSmall = maxHeight < 290.dp && maxWidth < 320.dp
        Surface(
            Modifier.padding(if (isSmall) 8.dp else 16.dp).widthIn(max = 380.dp).testTag("game_panel").semantics { paneTitle = title },
            shape = RoundedCornerShape(24.dp), color = MaterialTheme.colorScheme.surface, contentColor = MaterialTheme.colorScheme.onSurface,
        ) {
            val speech = if (spoken == null) Modifier else Modifier.semantics { contentDescription = "$text $spoken" }
            Column(
                Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).then(speech).padding(if (isSmall) 12.dp else 20.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(title, Modifier.semantics { heading() }, style = SignStyle.copy(fontSize = if (isSmall) 24.sp else 30.sp, lineHeight = if (isSmall) 29.sp else 36.sp))
                if (record) Text(stringResource(R.string.games_new_record), style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.secondary, textAlign = TextAlign.Center)
                val detail = if (spoken == null) Modifier else Modifier.clearAndSetSemantics {}
                Text(text, Modifier.padding(bottom = 4.dp).then(detail), style = MaterialTheme.typography.bodyLarge, textAlign = TextAlign.Center)
                buttons()
            }
        }
    }
}

@Composable
internal fun PanelButton(text: Int, tag: String, onClick: () -> Unit) {
    val hands = LocalGameHands.current
    Button({ hands.rest(); onClick() }, Modifier.fillMaxWidth().testTag(tag)) { Text(stringResource(text), textAlign = TextAlign.Center) }
}

/** Two buttons of a panel side by side, or one under the other where a word of them would break. */
@Composable
internal fun PanelPair(buttons: @Composable () -> Unit) = Layout(buttons, Modifier.fillMaxWidth()) { parts, room ->
    val gap = 8.dp.roundToPx()
    val half = (room.maxWidth - gap) / 2
    val isBeside = parts.all { it.minIntrinsicWidth(Constraints.Infinity) <= half }
    val width = if (isBeside) half else room.maxWidth
    val height = parts.maxOf { it.maxIntrinsicHeight(width) }
    val placed = parts.map { it.measure(Constraints.fixed(width, height)) }
    layout(room.maxWidth, if (isBeside) height else (height + gap) * placed.size - gap) {
        placed.forEachIndexed { i, part -> if (isBeside) part.placeRelative((width + gap) * i, 0) else part.placeRelative(0, (height + gap) * i) }
    }
}

/**
 * The end of a game or of a round, with the button [again] that goes on. B-BR-GAME-04: it can come under the finger that
 * still taps the table, so its buttons wait too.
 */
@Composable
internal fun GameResult(
    title: String, text: String, record: Boolean = false, again: Int = R.string.games_play_again, onAgain: () -> Unit, onBack: (() -> Unit)? = null,
) {
    var ready by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { delay(QUIET_MILLIS); ready = true }
    GamePanel(title, text, record) {
        PanelButton(again, "game_result_main") { if (ready) onAgain() }
        if (onBack != null) OutlinedButton({ if (ready) onBack() }, Modifier.fillMaxWidth()) { Text(stringResource(R.string.games_all), textAlign = TextAlign.Center) }
    }
}

/** A question or a result ignores its buttons for this long: a second quick tap was not meant for them. */
internal const val QUIET_MILLIS = 700L
