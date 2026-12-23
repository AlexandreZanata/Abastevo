package com.anpfuel.domain.rule

import java.time.LocalDate
import java.time.temporal.ChronoUnit

/** Pictogram of a highlight; an unknown name in the published list becomes [OTHER]. */
enum class UpdateHighlightIcon { FUEL, TOLL, WEATHER, MAP, CHARGING, COMMUNITY, SAVINGS, OTHER }

/** One improvement and the first version that has it. [text] is keyed by language tag. */
data class UpdateHighlight(
    val sinceCode: Int,
    val icon: UpdateHighlightIcon,
    val text: Map<String, String>,
)

/** A published version newer than the installed one. */
data class UpdateNotice(
    val versionCode: Int,
    /** Null when the installed version does not follow the release numbering. */
    val versionName: String?,
    val highlights: List<UpdateHighlight> = emptyList(),
)

/** When Explorar may show the update notice, and what it says (B-BR-UPDATE-01). */
object UpdateNoticeRule {

    /** Releases can leave several times a day; the driver hears about them once a week at most. */
    const val INTERVAL_DAYS = 7L
    const val MAX_HIGHLIGHTS = 3

    fun isDue(lastShown: LocalDate?, today: LocalDate): Boolean =
        // A clock moved back must not silence the notice until that date returns.
        lastShown == null || lastShown.isAfter(today) || ChronoUnit.DAYS.between(lastShown, today) >= INTERVAL_DAYS

    fun notice(
        installedCode: Int,
        installedName: String,
        availableCode: Int,
        published: List<UpdateHighlight>,
    ): UpdateNotice? {
        if (availableCode <= installedCode) return null
        return UpdateNotice(
            versionCode = availableCode,
            versionName = versionName(installedCode, installedName, availableCode),
            highlights = published
                .filter { it.sinceCode in (installedCode + 1)..availableCode }
                .sortedByDescending { it.sinceCode }
                .take(MAX_HIGHLIGHTS),
        )
    }

    /** Google Play tells only the version code; each release adds one to the code and to the patch. */
    private fun versionName(installedCode: Int, installedName: String, availableCode: Int): String? {
        val (major, minor, patch) = RELEASE_NAME.matchEntire(installedName)?.destructured ?: return null
        return "$major.$minor.${patch.toInt() + availableCode - installedCode}"
    }

    private val RELEASE_NAME = Regex("([0-9]{1,4})\\.([0-9]{1,4})\\.([0-9]{1,6})")
}
