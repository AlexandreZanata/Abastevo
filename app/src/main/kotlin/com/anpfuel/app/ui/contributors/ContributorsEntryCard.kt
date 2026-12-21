package com.anpfuel.app.ui.contributors

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R

const val CONTRIBUTORS_ENTRY_TEST_TAG = "profile_contributors_entry"

internal val ContributorsHeroBgStart = Color(0xFF06100D)
internal val ContributorsHeroBgMid = Color(0xFF071A13)
internal val ContributorsHeroBgEnd = Color(0xFF022A19)
internal val ContributorsHeroBorder = Color(0xFF1A382A)
internal val ContributorsHeroAccent = Color(0xFF51F898)
internal val ContributorsHeroSubtitle = Color(0xFFC2CDC7)
private val ContributorsHeroContour = ContributorsHeroAccent.copy(alpha = 0.09f)

internal fun Modifier.contributorsHeroBackground(): Modifier = drawWithCache {
    val w = size.width
    val h = size.height
    val gradient = Brush.linearGradient(
        0.0f to ContributorsHeroBgStart,
        0.52f to ContributorsHeroBgMid,
        1.0f to ContributorsHeroBgEnd,
        start = Offset(0f, h * 0.85f),
        end = Offset(w, 0f),
    )
    val contours = listOf(
        Path().apply {
            moveTo(w * 0.64f, -h * 0.08f)
            cubicTo(w * 0.60f, h * 0.28f, w * 0.78f, h * 0.56f, w * 0.74f, h * 1.08f)
        },
        Path().apply {
            moveTo(w * 0.76f, -h * 0.08f)
            cubicTo(w * 0.72f, h * 0.26f, w * 0.89f, h * 0.52f, w * 0.87f, h * 1.08f)
        },
        Path().apply {
            moveTo(w * 0.88f, -h * 0.08f)
            cubicTo(w * 0.84f, h * 0.22f, w * 0.96f, h * 0.44f, w * 1.06f, h * 0.72f)
        },
    )
    val stroke = Stroke(width = 1.dp.toPx(), cap = StrokeCap.Round)
    onDrawBehind {
        drawRect(gradient)
        contours.forEach { path ->
            drawPath(path = path, color = ContributorsHeroContour, style = stroke)
        }
    }
}

/** Last Profile item: deep emerald project-contributors banner matching Abastevo Premium. */
@Composable
fun ProfileContributorsEntry(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Card(
        onClick = onClick,
        modifier = modifier
            .fillMaxWidth()
            .testTag(CONTRIBUTORS_ENTRY_TEST_TAG),
        shape = RoundedCornerShape(18.dp),
        colors = CardDefaults.cardColors(
            containerColor = ContributorsHeroBgStart,
            contentColor = Color.White,
        ),
        border = BorderStroke(1.dp, ContributorsHeroBorder),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .contributorsHeroBackground()
                .padding(horizontal = 14.dp, vertical = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Image(
                painter = painterResource(R.drawable.ic_contributors_group_3d),
                contentDescription = null,
                contentScale = ContentScale.Fit,
                modifier = Modifier
                    .width(46.dp)
                    .height(34.dp),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = stringResource(R.string.contributors_entry_title),
                    style = MaterialTheme.typography.titleMedium.copy(
                        fontSize = 15.5.sp,
                        fontWeight = FontWeight.ExtraBold,
                    ),
                    color = Color.White,
                    maxLines = 1,
                )
                Text(
                    text = stringResource(R.string.contributors_entry_subtitle),
                    style = MaterialTheme.typography.bodySmall,
                    color = ContributorsHeroSubtitle,
                )
            }
            Icon(
                imageVector = Icons.Default.ChevronRight,
                contentDescription = null,
                tint = ContributorsHeroAccent,
                modifier = Modifier.size(22.dp),
            )
        }
    }
}
