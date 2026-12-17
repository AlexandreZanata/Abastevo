package com.anpfuel.app.ui.community

import android.net.Uri
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.data.local.media.DriverPhotoCodec
import com.anpfuel.data.local.media.DriverPhotoSource
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverDirectory
import com.anpfuel.domain.community.DriverOwner
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoCrop
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoRemoved
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverSessionRequired
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class CommunityDriversViewModelTest {
    private val main = StandardTestDispatcher()
    private val directory = mockk<DriverDirectory>()
    private val codec = mockk<DriverPhotoCodec>()
    private val person = DriverProfile("abcd-efgh-jkmn", 8, false)
    private val owner = object : DriverOwner { override val profile = person }
    private val updated = object : DriverOwner { override val profile = person.copy(hasPhoto = true) }
    private val image = DriverPhoto(byteArrayOf(-1, -40, -1, -39), 95, 0.98)
    private val uri = mockk<Uri>()
    private val source = mockk<DriverPhotoSource>()
    private val turned = mockk<DriverPhotoSource>()
    private val vm = CommunityDriversViewModel(CommunityDrivers(directory), codec)

    @BeforeEach
    fun setup() {
        Dispatchers.setMain(main)
        coEvery { directory.ranking(any()) } returns listOf(person)
        coEvery { directory.mine() } returns owner
        coEvery { codec.load(uri) } returns source
        coEvery { codec.crop(any(), any()) } returns image
        coEvery { codec.rotate(source) } returns turned
    }

    @AfterEach
    fun reset() {
        Dispatchers.resetMain()
    }

    @Test
    fun lateCityAndProfileResponsesCannotReplaceTheCurrentRanking() = runTest(main) {
        val city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
        coEvery { directory.ranking(match { it.cityCode != null }) } coAnswers {
            withContext(NonCancellable) { delay(500) }
            listOf(person.copy(contributions = 2))
        }
        coEvery { directory.profile(person) } coAnswers {
            withContext(NonCancellable) { delay(300) }
            person
        }
        vm.open(city)
        runCurrent()
        vm.ranking(DriverArea.STATE)
        runCurrent()
        vm.profile(person)
        runCurrent()
        assertTrue(vm.back())
        advanceUntilIdle()
        assertEquals(DriverArea.STATE, vm.state.value.area)
        assertEquals(DriverPage.RANKING, vm.state.value.page)
        assertEquals(listOf(person), vm.state.value.rows)
    }

    @Test
    fun pickerPreviewAndCancellationNeverPublishAndLateResultsAreDiscarded() = runTest(main) {
        vm.open(null)
        runCurrent()
        assertEquals(DriverArea.BRAZIL, vm.state.value.area)
        vm.profile(null)
        runCurrent()
        vm.beginPick()
        vm.picked(uri)
        runCurrent()
        assertEquals(DriverPage.CROP, vm.state.value.page)
        assertNull(vm.state.value.preview)
        vm.useCrop()
        runCurrent()
        assertSame(image, vm.state.value.preview)
        // Back from the preview returns to the frame, then to the profile without the selection.
        assertTrue(vm.back())
        assertEquals(DriverPage.CROP, vm.state.value.page)
        assertNull(vm.state.value.preview)
        assertSame(source, vm.state.value.source)
        assertTrue(vm.back())
        assertEquals(DriverPage.MINE, vm.state.value.page)
        assertNull(vm.state.value.source)
        vm.beginPick()
        vm.close()
        vm.picked(uri)
        runCurrent()
        assertNull(vm.state.value.owner)
        coVerify(exactly = 1) { codec.load(any()) }
        coVerify(exactly = 1) { codec.crop(any(), any()) }
        coVerify(exactly = 0) { directory.publish(any(), any()) }
    }

    @Test
    fun doubleTapIsOneConfirmedUploadAndRemovalAlsoRequiresConfirmation() = runTest(main) {
        coEvery { directory.publish(owner, image) } returns updated
        coEvery { directory.remove(updated) } returns owner
        vm.profile(null)
        runCurrent()
        vm.beginPick()
        vm.picked(uri)
        runCurrent()
        vm.useCrop()
        runCurrent()
        vm.confirm()
        vm.confirm()
        runCurrent()
        assertSame(updated, vm.state.value.owner)
        assertNull(vm.state.value.preview)
        vm.askRemoval()
        assertTrue(vm.back())
        coVerify(exactly = 0) { directory.remove(any()) }
        vm.askRemoval()
        vm.confirm()
        vm.confirm()
        runCurrent()
        assertSame(owner, vm.state.value.owner)
        coVerify(exactly = 1) { directory.publish(owner, image) }
        coVerify(exactly = 1) { directory.remove(updated) }
    }

    @Test
    fun ambiguousNetworkFailureRefreshesTheOwnerInsteadOfRetryingAnUpload() = runTest(main) {
        coEvery { directory.publish(owner, image) } throws IOException()
        vm.profile(null)
        runCurrent()
        vm.beginPick()
        vm.picked(uri)
        runCurrent()
        vm.useCrop()
        runCurrent()
        vm.confirm()
        runCurrent()
        assertEquals(DriverIssue.NETWORK, vm.state.value.issue)
        assertNull(vm.state.value.preview)
        coEvery { directory.mine() } throws DriverSessionRequired()
        vm.retry()
        runCurrent()
        assertEquals(DriverIssue.SIGN_IN, vm.state.value.issue)
        coVerify(exactly = 1) { directory.publish(owner, image) }
    }

    @Test
    fun aReportNeedsAReasonAndADoubleTapSendsOne() = runTest(main) {
        val other = person.copy(hasPhoto = true)
        coEvery { directory.profile(other) } returns other
        coEvery { directory.report(other, DriverPhotoReason.SEXUAL) } returns DriverPhotoReport.RECEIVED
        vm.profile(other)
        runCurrent()
        vm.askReport()
        assertEquals(DriverPage.REPORT, vm.state.value.page)
        vm.report()
        runCurrent()
        coVerify(exactly = 0) { directory.report(any(), any()) }
        vm.reason(DriverPhotoReason.SEXUAL)
        vm.report()
        vm.report()
        assertTrue(vm.back())
        runCurrent()
        assertEquals(DriverPhotoReport.RECEIVED, vm.state.value.report)
        vm.report()
        runCurrent()
        coVerify(exactly = 1) { directory.report(other, DriverPhotoReason.SEXUAL) }
        assertTrue(vm.back())
        assertEquals(DriverPage.PROFILE, vm.state.value.page)
        assertEquals(other, vm.state.value.profile)
        assertNull(vm.state.value.report)
        assertNull(vm.state.value.reason)
    }

    @Test
    fun onlyAnotherDriversVisiblePhotoCanBeReported() = runTest(main) {
        coEvery { directory.profile(person) } returns person
        coEvery { directory.mine() } returns updated
        vm.askReport()
        assertEquals(DriverPage.RANKING, vm.state.value.page)
        vm.profile(person)
        runCurrent()
        vm.askReport()
        assertEquals(DriverPage.PROFILE, vm.state.value.page)
        vm.profile(null)
        runCurrent()
        vm.askReport()
        assertEquals(DriverPage.MINE, vm.state.value.page)
    }

    @Test
    fun aFailedReportKeepsTheReasonAndAGonePhotoReloadsTheProfile() = runTest(main) {
        val other = person.copy(hasPhoto = true)
        coEvery { directory.profile(other) } returns other andThen person
        coEvery { directory.report(other, DriverPhotoReason.SPAM) } throws IOException() andThenThrows
            DriverSessionRequired() andThen DriverPhotoReport.GONE
        vm.profile(other)
        runCurrent()
        vm.askReport()
        vm.reason(DriverPhotoReason.SPAM)
        vm.report()
        runCurrent()
        assertEquals(DriverIssue.NETWORK, vm.state.value.issue)
        assertEquals(DriverPage.REPORT, vm.state.value.page)
        assertEquals(DriverPhotoReason.SPAM, vm.state.value.reason)
        vm.retry()
        runCurrent()
        assertEquals(DriverIssue.SIGN_IN, vm.state.value.issue)
        vm.retry()
        runCurrent()
        assertEquals(DriverPhotoReport.GONE, vm.state.value.report)
        vm.back()
        runCurrent()
        assertEquals(person, vm.state.value.profile)
        coVerify(exactly = 2) { directory.profile(any()) }
    }

    @Test
    fun anImageRemovedByModerationKeepsTheOwnerOnTheProfile() = runTest(main) {
        coEvery { directory.publish(owner, image) } throws DriverPhotoRemoved()
        vm.profile(null)
        runCurrent()
        vm.beginPick()
        vm.picked(uri)
        runCurrent()
        vm.useCrop()
        runCurrent()
        vm.confirm()
        runCurrent()
        assertEquals(DriverIssue.REMOVED, vm.state.value.issue)
        assertEquals(DriverPage.MINE, vm.state.value.page)
        assertSame(owner, vm.state.value.owner)
        assertNull(vm.state.value.preview)
    }

    @Test
    fun theFrameZoomAndQuarterTurnStayLocalUntilUseCrop() = runTest(main) {
        vm.profile(null)
        runCurrent()
        vm.crop(DriverPhotoCrop(zoom = 2f))
        assertEquals(DriverPhotoCrop(), vm.state.value.crop)
        vm.beginPick()
        vm.picked(uri)
        runCurrent()
        vm.crop(DriverPhotoCrop(zoom = 2f, panX = 0.5f))
        assertEquals(DriverPhotoCrop(zoom = 2f, panX = 0.5f), vm.state.value.crop)
        vm.rotate()
        runCurrent()
        assertSame(turned, vm.state.value.source)
        assertEquals(DriverPhotoCrop(), vm.state.value.crop)
        vm.crop(DriverPhotoCrop(zoom = 1.5f))
        vm.resetCrop()
        vm.crop(DriverPhotoCrop(zoom = 3f, panY = -1f))
        vm.useCrop()
        vm.useCrop()
        runCurrent()
        assertEquals(DriverPage.PREVIEW, vm.state.value.page)
        coVerify(exactly = 1) { codec.crop(turned, DriverPhotoCrop(zoom = 3f, panY = -1f)) }
        coVerify(exactly = 0) { directory.publish(any(), any()) }
    }

    @Test
    fun aFailedCropStaysOnTheFrameAndBackDropsALateResult() = runTest(main) {
        var crops = 0
        coEvery { codec.crop(source, any()) } coAnswers {
            if (crops++ == 0) throw IllegalStateException("drivers.photo-quality")
            delay(500)
            image
        }
        vm.profile(null)
        runCurrent()
        vm.beginPick()
        vm.picked(uri)
        runCurrent()
        vm.useCrop()
        runCurrent()
        assertEquals(DriverPage.CROP, vm.state.value.page)
        assertEquals(DriverIssue.IMAGE, vm.state.value.issue)
        assertSame(source, vm.state.value.source)
        vm.useCrop()
        runCurrent()
        assertTrue(vm.back())
        advanceUntilIdle()
        assertEquals(DriverPage.MINE, vm.state.value.page)
        assertNull(vm.state.value.preview)
        assertNull(vm.state.value.source)
        assertFalse(vm.state.value.busy)
    }

    @Test
    fun profileAndAccountOpenMyProfileDirectlyAndBackClosesIt() = runTest(main) {
        vm.openMine()
        vm.openMine()
        runCurrent()
        assertEquals(DriverPage.MINE, vm.state.value.page)
        assertSame(owner, vm.state.value.owner)
        coVerify(exactly = 1) { directory.mine() }
        coVerify(exactly = 0) { directory.ranking(any()) }
        vm.beginPick()
        vm.picked(uri)
        runCurrent()
        assertTrue(vm.back())
        assertEquals(DriverPage.MINE, vm.state.value.page)
        assertFalse(vm.back())
        assertEquals(DriversState(), vm.state.value)
        // From the ranking, Back on My public profile still returns to the list.
        vm.open(null)
        runCurrent()
        vm.profile(null)
        runCurrent()
        assertTrue(vm.back())
        runCurrent()
        assertEquals(DriverPage.RANKING, vm.state.value.page)
    }
}
