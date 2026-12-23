package com.anpfuel.app.ui.home

import com.anpfuel.app.BuildConfig
import com.anpfuel.app.update.AppUpdates
import com.anpfuel.data.local.preferences.UpdateNoticeStore
import com.anpfuel.data.remote.AppReleaseHttpClient
import com.anpfuel.domain.rule.UpdateHighlight
import com.anpfuel.domain.rule.UpdateNotice
import com.anpfuel.domain.rule.UpdateNoticeRule
import java.time.LocalDate
import javax.inject.Inject
import kotlinx.coroutines.CancellationException

/** B-BR-UPDATE-01: the notice Explorar shows when a newer version is out, once a week at most. */
class HomeUpdateNotice internal constructor(
    private val lastShown: () -> LocalDate?,
    private val recordShown: (LocalDate) -> Unit,
    private val availableCode: suspend () -> Int?,
    private val highlights: suspend () -> List<UpdateHighlight>,
    private val installedCode: Int,
    private val installedName: String,
    private val today: () -> LocalDate = LocalDate::now,
) {
    @Inject constructor(store: UpdateNoticeStore, updates: AppUpdates, releases: AppReleaseHttpClient) : this(
        store::lastShown,
        store::recordShown,
        updates::availableVersionCode,
        releases::highlights,
        BuildConfig.VERSION_CODE,
        BuildConfig.VERSION_NAME,
    )

    /** Local check only: a driver who saw the notice this week costs no request. */
    fun mayBeDue(): Boolean = UpdateNoticeRule.isDue(lastShown(), today())

    /** The notice to show now, recording the day; null when there is nothing to say. */
    suspend fun load(): UpdateNotice? {
        val day = today()
        if (!UpdateNoticeRule.isDue(lastShown(), day)) return null
        val available = silently { availableCode() } ?: return null
        if (available <= installedCode) return null
        // The list is a bonus: without it the notice still says that a version is out.
        val published = silently { highlights() }.orEmpty()
        return UpdateNoticeRule.notice(installedCode, installedName, available, published)?.also { recordShown(day) }
    }

    private suspend fun <T> silently(read: suspend () -> T?): T? = try {
        read()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }
}
