package com.anpfuel.app.ui.onboarding

import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.anpfuel.app.ui.theme.AbastevoSpacing

/**
 * Size of the onboarding page illustration. The title and body always fit
 * first: on a short page the hero ring shrinks into the room left over, and
 * below [MinRing] it is dropped instead of pushing the text out of view.
 */
internal object OnboardingHeroSizing {

    val FullRing: Dp = 168.dp
    val FullBadge: Dp = 104.dp
    val FullIcon: Dp = 48.dp
    val MinRing: Dp = 96.dp

    /** Gap above the title plus its top padding and the gap above the body. */
    val TextGaps: Dp = AbastevoSpacing.lg * 2 + AbastevoSpacing.sm

    /** Ring diameter for a page of [available] height, or null when the hero must go. */
    fun ringSize(available: Dp, textHeight: Dp): Dp? {
        val room = available - textHeight - TextGaps
        return when {
            room >= FullRing -> FullRing
            room >= MinRing -> room
            else -> null
        }
    }

    fun badgeSize(ring: Dp): Dp = FullBadge * (ring / FullRing)

    fun iconSize(ring: Dp): Dp = FullIcon * (ring / FullRing)
}
