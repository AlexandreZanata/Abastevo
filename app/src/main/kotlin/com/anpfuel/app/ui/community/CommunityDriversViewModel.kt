package com.anpfuel.app.ui.community

import android.graphics.Bitmap
import android.net.Uri
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.data.local.media.DriverPhotoCodec
import com.anpfuel.data.local.media.DriverPhotoSource
import com.anpfuel.domain.coins.RankingBoard
import com.anpfuel.domain.coins.coinDay
import com.anpfuel.domain.coins.valueOrNull
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverOwner
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoCrop
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoRemoved
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.DriverSessionRequired
import com.anpfuel.domain.community.FeedCity
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import java.time.YearMonth
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

internal enum class DriverPage { RANKING, PROFILE, MINE, CROP, PREVIEW, REMOVE, REPORT }
internal enum class DriverIssue { NETWORK, SIGN_IN, IMAGE, REMOVED }

internal data class DriversState(
    val area: DriverArea = DriverArea.BRAZIL,
    val page: DriverPage = DriverPage.RANKING,
    val rows: List<DriverProfile> = emptyList(),
    /** The ranking of the month (B-BR-COIN-23); null shows [rows], the ranking of all contributions. */
    val board: RankingBoard? = null,
    /** Set while the monthly ranking is the one on the screen, also between two reads of it. */
    val month: YearMonth? = null,
    val profile: DriverProfile? = null,
    val owner: DriverOwner? = null,
    val preview: DriverPhoto? = null,
    val busy: Boolean = false,
    val issue: DriverIssue? = null,
    val selected: DriverProfile? = null,
    val reason: DriverPhotoReason? = null,
    val report: DriverPhotoReport? = null,
    /** The picked image while the owner frames it; kept on the preview so Back can adjust the frame. */
    val source: DriverPhotoSource? = null,
    val crop: DriverPhotoCrop = DriverPhotoCrop(),
) {
    val confirming get() = page == DriverPage.PREVIEW || page == DriverPage.REMOVE
    val sending get() = busy && (confirming || page == DriverPage.REPORT)
}

@HiltViewModel
class CommunityDriversViewModel @Inject constructor(
    private val drivers: CommunityDrivers,
    private val codec: DriverPhotoCodec,
    private val community: CommunityMissions?,
) : ViewModel() {
    constructor(drivers: CommunityDrivers, codec: DriverPhotoCodec) : this(drivers, codec, null)

    private val mutable = MutableStateFlow(DriversState())
    internal val state = mutable.asStateFlow()
    private var city: FeedCity? = null
    private var task: Job? = null
    private var opened = false
    private var byMonth = false
    private var pickerOwner: DriverOwner? = null
    /** The first page when it is not the ranking: a profile opened from another screen. Back from it closes. */
    private var only: DriverPage? = null

    /** [month] while the coins program runs (B-BR-COIN-19, -23); the server gives the month also without it. */
    internal fun open(locality: FeedCity?, month: Boolean = false) {
        if (opened && city == locality && byMonth == month) return
        city = locality
        byMonth = month
        opened = true
        only = null
        mutable.value = if (month) DriversState(month = YearMonth.from(coinDay(Instant.now()))) else DriversState()
        ranking(if (city == null) DriverArea.BRAZIL else DriverArea.CITY)
    }

    internal fun openMine() {
        if (!opened || only != DriverPage.MINE) openOnly(null)
    }

    internal fun openDriver(driver: DriverProfile) {
        if (!opened || only != DriverPage.PROFILE || state.value.selected?.alias != driver.alias) openOnly(driver)
    }

    private fun openOnly(driver: DriverProfile?) {
        city = null
        opened = true
        only = if (driver == null) DriverPage.MINE else DriverPage.PROFILE
        profile(driver)
    }

    internal fun ranking(area: DriverArea) {
        val query = DriverRanking(area, city)
        load(DriversState(area, month = state.value.month)) {
            val board = monthly(area, query)
            if (board != null) it.copy(board = board, month = board.month)
            else it.copy(rows = drivers.ranking(query), month = null)
        }
    }

    /** Null when the server has no monthly ranking to give now. */
    private suspend fun monthly(area: DriverArea, query: DriverRanking): RankingBoard? {
        if (!byMonth) return null
        val ranking = community?.monthlyRanking(query)?.valueOrNull() ?: return null
        val standing = city?.let { community.standing(it).valueOrNull() }
        return RankingBoard.of(ranking, area, ownAlias = null, standing)
    }

    internal fun profile(driver: DriverProfile?) {
        val next = DriversState(
            area = state.value.area,
            page = if (driver == null) DriverPage.MINE else DriverPage.PROFILE,
            selected = driver,
            month = state.value.month,
        )
        load(next) {
            if (driver == null) {
                val owner = drivers.mine()
                it.copy(profile = owner.profile, owner = owner)
            } else {
                it.copy(profile = drivers.profile(driver))
            }
        }
    }

    internal fun retry() {
        val current = state.value
        when (current.page) {
            DriverPage.RANKING -> ranking(current.area)
            DriverPage.REPORT -> report()
            else -> profile(current.selected)
        }
    }

    internal fun beginPick() {
        pickerOwner = state.value.owner
    }

    internal fun picked(uri: Uri?, failed: Boolean = false) {
        val before = state.value
        val candidate = pickerOwner
        pickerOwner = null
        if (candidate == null || candidate !== before.owner || before.page != DriverPage.MINE || before.busy) return
        if (failed) {
            mutable.value = before.copy(issue = DriverIssue.IMAGE)
        } else if (uri != null) {
            load(before, DriverIssue.IMAGE) {
                it.copy(page = DriverPage.CROP, source = codec.load(uri), crop = DriverPhotoCrop())
            }
        }
    }

    /** B-BR-DRIVER-PHOTO-05: gestures and the zoom slider only move the frame locally. */
    internal fun crop(frame: DriverPhotoCrop) {
        val current = state.value
        if (current.page == DriverPage.CROP && !current.busy && current.source != null) {
            mutable.value = current.copy(crop = frame)
        }
    }

    internal fun rotate() {
        val current = state.value
        val source = current.source ?: return
        if (current.page != DriverPage.CROP || current.busy) return
        load(current, DriverIssue.IMAGE) { it.copy(source = codec.rotate(source), crop = DriverPhotoCrop()) }
    }

    internal fun resetCrop() = crop(DriverPhotoCrop())

    internal fun useCrop() {
        val current = state.value
        val source = current.source ?: return
        if (current.page != DriverPage.CROP || current.busy) return
        load(current, DriverIssue.IMAGE) { it.copy(page = DriverPage.PREVIEW, preview = codec.crop(source, it.crop)) }
    }

    internal fun askRemoval() {
        val before = state.value
        if (!before.busy && before.page == DriverPage.MINE && before.owner?.profile?.hasPhoto == true) {
            mutable.value = before.copy(page = DriverPage.REMOVE, issue = null)
        }
    }

    internal fun askReport() {
        val before = state.value
        if (!before.busy && before.page == DriverPage.PROFILE && before.profile?.hasPhoto == true) {
            mutable.value = before.copy(page = DriverPage.REPORT, issue = null)
        }
    }

    internal fun reason(value: DriverPhotoReason) {
        val before = state.value
        if (!before.busy && before.page == DriverPage.REPORT && before.report == null) {
            mutable.value = before.copy(reason = value)
        }
    }

    internal fun report() {
        val current = state.value
        val driver = current.profile ?: return
        val reason = current.reason ?: return
        if (current.page != DriverPage.REPORT || current.busy || current.report != null) return
        load(current) { it.copy(report = drivers.report(driver, reason)) }
    }

    internal fun confirm() {
        val current = state.value
        val owner = current.owner ?: return
        if (!current.confirming || current.busy) return
        load(current) {
            val updated = when (it.page) {
                DriverPage.PREVIEW -> drivers.publish(owner, requireNotNull(it.preview), confirmedPublic = true)
                DriverPage.REMOVE -> drivers.remove(owner, confirmed = true)
                else -> error("drivers.unexpected-page")
            }
            DriversState(area = it.area, month = it.month, page = DriverPage.MINE, owner = updated, profile = updated.profile)
        }
    }

    /** Back cancels the local edit before returning to the list. Only a confirmed request must finish. */
    internal fun back(): Boolean {
        val current = state.value
        when {
            current.sending -> Unit
            current.page == DriverPage.CROP -> {
                task?.cancel()
                mutable.value = current.copy(page = DriverPage.MINE, source = null, crop = DriverPhotoCrop(), busy = false, issue = null)
            }
            current.page == DriverPage.PREVIEW && current.source != null ->
                mutable.value = current.copy(page = DriverPage.CROP, preview = null, issue = null)
            current.confirming ->
                mutable.value = current.copy(page = DriverPage.MINE, preview = null, source = null, issue = null)
            current.report == DriverPhotoReport.GONE -> profile(current.selected)
            current.page == DriverPage.REPORT ->
                mutable.value = current.copy(page = DriverPage.PROFILE, reason = null, report = null, issue = null)
            current.page == only -> {
                close()
                return false
            }
            current.page != DriverPage.RANKING -> ranking(current.area)
            else -> {
                close()
                return false
            }
        }
        return true
    }

    internal fun close() {
        task?.cancel()
        pickerOwner = null
        opened = false
        only = null
        city = null
        mutable.value = DriversState()
    }

    internal suspend fun image(driver: DriverProfile, thumbnail: Boolean): Bitmap =
        codec.display(drivers.photo(driver), thumbnail)

    internal suspend fun preview(photo: DriverPhoto): Bitmap = codec.display(photo.jpeg(), thumbnail = false)

    private fun load(
        next: DriversState,
        failure: DriverIssue = DriverIssue.NETWORK,
        request: suspend (DriversState) -> DriversState,
    ) {
        task?.cancel()
        val start = next.copy(issue = null)
        mutable.value = start.copy(busy = true)
        task = viewModelScope.launch {
            val result = try {
                request(start)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Exception) {
                val issue = if (error is DriverSessionRequired) DriverIssue.SIGN_IN else failure
                when {
                    // A definite refusal. The owner can pick another image right away.
                    error is DriverPhotoRemoved ->
                        start.copy(page = DriverPage.MINE, preview = null, source = null, issue = DriverIssue.REMOVED)
                    // A failed command can already have reached the service. Re-read before another edit.
                    start.confirming -> DriversState(area = start.area, month = start.month, page = DriverPage.MINE, issue = issue)
                    else -> start.copy(issue = issue)
                }
            }
            ensureActive()
            mutable.value = result.copy(busy = false)
        }
    }
}
