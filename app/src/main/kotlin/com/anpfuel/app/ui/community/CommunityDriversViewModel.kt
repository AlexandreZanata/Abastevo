package com.anpfuel.app.ui.community

import android.graphics.Bitmap
import android.net.Uri
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.data.local.media.DriverPhotoCodec
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverOwner
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoRemoved
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.DriverSessionRequired
import com.anpfuel.domain.community.FeedCity
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

internal enum class DriverPage { RANKING, PROFILE, MINE, PREVIEW, REMOVE, REPORT }
internal enum class DriverIssue { NETWORK, SIGN_IN, IMAGE, REMOVED }

internal data class DriversState(
    val area: DriverArea = DriverArea.BRAZIL,
    val page: DriverPage = DriverPage.RANKING,
    val rows: List<DriverProfile> = emptyList(),
    val profile: DriverProfile? = null,
    val owner: DriverOwner? = null,
    val preview: DriverPhoto? = null,
    val busy: Boolean = false,
    val issue: DriverIssue? = null,
    val selected: DriverProfile? = null,
    val reason: DriverPhotoReason? = null,
    val report: DriverPhotoReport? = null,
) {
    val confirming get() = page == DriverPage.PREVIEW || page == DriverPage.REMOVE
    val sending get() = busy && (confirming || page == DriverPage.REPORT)
}

@HiltViewModel
class CommunityDriversViewModel @Inject constructor(
    private val drivers: CommunityDrivers,
    private val codec: DriverPhotoCodec,
) : ViewModel() {
    private val mutable = MutableStateFlow(DriversState())
    internal val state = mutable.asStateFlow()
    private var city: FeedCity? = null
    private var task: Job? = null
    private var opened = false
    private var pickerOwner: DriverOwner? = null

    internal fun open(locality: FeedCity?) {
        if (opened && city == locality) return
        city = locality
        opened = true
        ranking(if (city == null) DriverArea.BRAZIL else DriverArea.CITY)
    }

    internal fun ranking(area: DriverArea) {
        val query = DriverRanking(area, city)
        load(DriversState(area)) { it.copy(rows = drivers.ranking(query)) }
    }

    internal fun profile(driver: DriverProfile?) {
        val next = DriversState(
            area = state.value.area,
            page = if (driver == null) DriverPage.MINE else DriverPage.PROFILE,
            selected = driver,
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
                it.copy(page = DriverPage.PREVIEW, preview = codec.prepare(uri))
            }
        }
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
            DriversState(area = it.area, page = DriverPage.MINE, owner = updated, profile = updated.profile)
        }
    }

    /** Back cancels the local edit before returning to the list. Only a confirmed request must finish. */
    internal fun back(): Boolean {
        val current = state.value
        when {
            current.sending -> Unit
            current.confirming ->
                mutable.value = current.copy(page = DriverPage.MINE, preview = null, issue = null)
            current.report == DriverPhotoReport.GONE -> profile(current.selected)
            current.page == DriverPage.REPORT ->
                mutable.value = current.copy(page = DriverPage.PROFILE, reason = null, report = null, issue = null)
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
                        start.copy(page = DriverPage.MINE, preview = null, issue = DriverIssue.REMOVED)
                    // A failed command can already have reached the service. Re-read before another edit.
                    start.confirming -> DriversState(area = start.area, page = DriverPage.MINE, issue = issue)
                    else -> start.copy(issue = issue)
                }
            }
            ensureActive()
            mutable.value = result.copy(busy = false)
        }
    }
}
