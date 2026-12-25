package com.anpfuel.app.ui.premium

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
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
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R

// The look of the Premium cards: the same on the Premium page and on the cards that lead to it.

internal val PremiumHeroBgStart = Color(0xFF050808)
internal val PremiumHeroBgMid = Color(0xFF061510)
internal val PremiumHeroBgEnd = Color(0xFF032A1B)
internal val PremiumHeroBorder = Color(0xFF1A382A)
internal val PremiumHeroTitleGreen = Color(0xFF52F4A1)
internal val PremiumHeroAccent = Color(0xFF4EF79C)
internal val PremiumHeroOnAccent = Color(0xFF061A10)
internal val PremiumHeroIconTile = Color(0xFF07321E)
internal val PremiumHeroSubtitle = Color(0xFFC2CDC7)
internal val PremiumHeroPriceSuffix = Color(0xFFD6E0DA)
internal val PremiumHeroNote = Color(0xFFC0CCC6)
internal val PremiumHeroContour = PremiumHeroTitleGreen.copy(alpha = 0.09f)
internal val PremiumHeroDivider = Color.White.copy(alpha = 0.22f)
internal val PremiumHeroDisabledFill = Color(0xFF23382E)
internal val PremiumHeroDisabledContent = Color(0xFF8CA095)

/** Deep emerald gradient with delicate topographic contours sweeping behind the top-right crown. */
internal fun Modifier.premiumHeroBackground(): Modifier = drawWithCache {
    val w = size.width
    val h = size.height
    val gradient = Brush.linearGradient(
        0.0f to PremiumHeroBgStart,
        0.52f to PremiumHeroBgMid,
        1.0f to PremiumHeroBgEnd,
        start = Offset(0f, h * 0.85f),
        end = Offset(w, 0f),
    )
    val contours = listOf(
        Path().apply {
            moveTo(w * 0.65f, -h * 0.04f)
            cubicTo(w * 0.64f, h * 0.11f, w * 0.79f, h * 0.18f, w * 0.88f, h * 0.25f)
            cubicTo(w * 0.96f, h * 0.31f, w * 1.01f, h * 0.32f, w * 1.06f, h * 0.30f)
        },
        Path().apply {
            moveTo(w * 0.72f, -h * 0.04f)
            cubicTo(w * 0.71f, h * 0.09f, w * 0.84f, h * 0.15f, w * 0.92f, h * 0.22f)
            cubicTo(w * 0.98f, h * 0.26f, w * 1.02f, h * 0.27f, w * 1.06f, h * 0.25f)
        },
        Path().apply {
            moveTo(w * 0.80f, -h * 0.04f)
            cubicTo(w * 0.79f, h * 0.07f, w * 0.90f, h * 0.13f, w * 0.97f, h * 0.18f)
            cubicTo(w * 1.01f, h * 0.21f, w * 1.04f, h * 0.22f, w * 1.06f, h * 0.20f)
        },
        Path().apply {
            moveTo(w * 0.88f, -h * 0.04f)
            cubicTo(w * 0.88f, h * 0.05f, w * 0.95f, h * 0.09f, w * 1.06f, h * 0.14f)
        },
        Path().apply {
            moveTo(w * 0.76f, h * 0.04f)
            cubicTo(w * 0.75f, h * 0.14f, w * 0.89f, h * 0.20f, w * 1.06f, h * 0.19f)
        },
    )
    val stroke = Stroke(width = 1.dp.toPx(), cap = StrokeCap.Round)
    onDrawBehind {
        drawRect(gradient)
        contours.forEach { path ->
            drawPath(path = path, color = PremiumHeroContour, style = stroke)
        }
    }
}

/** "Abastevo Premium", the second word in the accent. */
@Composable
internal fun premiumBrandTitle(): AnnotatedString {
    val brand = stringResource(R.string.premium_brand_prefix)
    val premium = stringResource(R.string.premium_section_title)
    return buildAnnotatedString {
        append(brand)
        append(' ')
        pushStyle(SpanStyle(color = PremiumHeroTitleGreen))
        append(premium)
        pop()
    }
}

/** The brand line with the golden crown that opens a Premium card. */
@Composable
internal fun PremiumHeroBrandRow(modifier: Modifier = Modifier) {
    Row(
        modifier = modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = premiumBrandTitle(),
            modifier = Modifier.weight(1f).semantics { heading() },
            style = MaterialTheme.typography.headlineMedium.copy(
                fontSize = 24.sp,
                lineHeight = 30.sp,
                fontWeight = FontWeight.ExtraBold,
            ),
            color = Color.White,
        )
        Image(
            painter = painterResource(R.drawable.ic_premium_crown_3d),
            contentDescription = null,
            modifier = Modifier.size(58.dp),
        )
    }
}

@Composable
internal fun PremiumHeroBenefitRow(
    icon: ImageVector,
    title: String,
    subtitle: String,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(40.dp)
                .background(PremiumHeroIconTile, RoundedCornerShape(12.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = PremiumHeroAccent,
                modifier = Modifier.size(22.dp),
            )
        }
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(1.dp),
        ) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                color = Color.White,
            )
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp, lineHeight = 16.sp),
                color = PremiumHeroSubtitle,
            )
        }
    }
}
