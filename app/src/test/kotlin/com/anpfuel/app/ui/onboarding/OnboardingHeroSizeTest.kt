package com.anpfuel.app.ui.onboarding

import androidx.compose.ui.unit.dp
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class OnboardingHeroSizeTest {

    // Title, body and the gaps between hero, title and body.
    private val textHeight = 150.dp
    private val gaps = OnboardingHeroSizing.TextGaps

    @Test
    fun tallPageKeepsTheFullHero() {
        val size = OnboardingHeroSizing.ringSize(available = 600.dp, textHeight = textHeight)

        assertEquals(OnboardingHeroSizing.FullRing, size)
    }

    @Test
    fun shortPageShrinksTheHeroSoTheTextStillFits() {
        val available = textHeight + gaps + 120.dp

        val size = OnboardingHeroSizing.ringSize(available = available, textHeight = textHeight)

        assertEquals(120.dp, size)
    }

    @Test
    fun pageTooShortForTheMinimumHeroDropsItForTheText() {
        val available = textHeight + gaps + OnboardingHeroSizing.MinRing - 1.dp

        assertNull(OnboardingHeroSizing.ringSize(available = available, textHeight = textHeight))
    }

    @Test
    fun badgeAndIconScaleWithTheRing() {
        val half = OnboardingHeroSizing.FullRing / 2

        assertEquals(OnboardingHeroSizing.FullBadge / 2, OnboardingHeroSizing.badgeSize(half))
        assertEquals(OnboardingHeroSizing.FullIcon / 2, OnboardingHeroSizing.iconSize(half))
    }
}
