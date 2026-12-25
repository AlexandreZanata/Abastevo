package com.anpfuel.app.ui.helpdesk

import android.content.Context
import androidx.core.app.NotificationChannelCompat
import androidx.core.app.NotificationManagerCompat
import com.anpfuel.app.R
import com.anpfuel.app.di.HelpdeskDeviceModule
import com.anpfuel.app.ui.helpdesk.recording.RECORDING_CHANNEL_ID
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingService
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingState
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingStatus
import com.anpfuel.app.ui.helpdesk.recording.recordingNoticeShown
import com.anpfuel.app.ui.helpdesk.recording.recordingReviewed
import io.mockk.every
import io.mockk.mockk
import io.mockk.mockkStatic
import io.mockk.unmockkStatic
import io.mockk.verify
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class HelpdeskRecordingTest {

    private val dispatcher = StandardTestDispatcher()
    private val sessions = FakeSessions()
    private val files = FakeFiles()
    private val recorder = FakeRecorder()
    private val drafts = HelpdeskDrafts(sessions, files, recorder, dispatcher)
    private val finished = ScreenRecordingStatus.Finished(HelpdeskTargets.NEW, "/private/screen.mp4")

    @AfterEach
    fun tearDown() {
        ScreenRecordingState.forget()
    }

    private val status get() = ScreenRecordingState.status.value

    @Test
    fun `B-BR-HELP-09 a recording of one account is deleted before the next one sees it`() = runTest(dispatcher) {
        drafts.keepForCurrentAccount()
        ScreenRecordingState.set(finished)

        sessions.account = "account-2"
        drafts.keepForCurrentAccount()

        assertEquals(ScreenRecordingStatus.Idle, status)
        assertEquals(listOf("/private/screen.mp4"), files.discarded)
        assertEquals(listOf(false), recorder.ended)
    }

    @Test
    fun `B-BR-HELP-09 the viewer of a recording stays only while it waits for the review of its draft`() {
        val path = finished.path

        assertEquals(path, reviewedRecording(finished, HelpdeskTargets.NEW, path))
        assertNull(reviewedRecording(finished, "another-report", path))
        assertNull(reviewedRecording(finished, HelpdeskTargets.NEW, null))
        assertNull(reviewedRecording(ScreenRecordingStatus.Idle, HelpdeskTargets.NEW, path))
    }

    @Test
    fun `a session that only ended keeps the recording for the same account`() = runTest(dispatcher) {
        drafts.keepForCurrentAccount()
        ScreenRecordingState.set(finished)

        sessions.account = null
        drafts.keepForCurrentAccount()
        sessions.account = "account-1"
        drafts.keepForCurrentAccount()

        assertEquals(finished, status)
        assertTrue(files.discarded.isEmpty())
    }

    @Test
    fun `a running recording is stopped and what it reports later is ignored`() {
        ScreenRecordingState.set(ScreenRecordingStatus.Recording(HelpdeskTargets.NEW))
        val since = ScreenRecordingState.round

        drafts.forget()

        assertEquals(listOf(true), recorder.ended)
        assertFalse(ScreenRecordingState.report(since, finished))
        assertEquals(ScreenRecordingStatus.Idle, status)
        assertTrue(ScreenRecordingState.report(ScreenRecordingState.round, finished))
    }

    @Test
    fun `a report racing with forgetting never survives it`() {
        val pool = Executors.newFixedThreadPool(2)
        try {
            repeat(2_000) {
                val since = ScreenRecordingState.round
                val gate = CountDownLatch(1)
                val reporting = pool.submit {
                    gate.await()
                    ScreenRecordingState.report(since, finished)
                }
                val forgetting = pool.submit {
                    gate.await()
                    ScreenRecordingState.forget()
                }
                gate.countDown()
                reporting.get()
                forgetting.get()

                assertEquals(ScreenRecordingStatus.Idle, status)
            }
        } finally {
            pool.shutdownNow()
        }
    }

    @Test
    fun `B-BR-HELP-10 sign-out takes the drafts, the recording and every copy on disk`() = runTest(dispatcher) {
        val draft = drafts.of(HelpdeskTargets.NEW)
        draft.value = HelpdeskDraftState(subject = "Mine alone")
        ScreenRecordingState.set(ScreenRecordingStatus.Recording(HelpdeskTargets.NEW))

        HelpdeskDeviceModule.helpdeskErasure(files, drafts).clear()

        assertEquals(HelpdeskDraftState(), draft.value)
        assertEquals(ScreenRecordingStatus.Idle, status)
        assertEquals(listOf(true), recorder.ended)
        assertEquals(1, files.cleared)
    }

    @Test
    fun `B-BR-HELP-09 a recording attached or discarded takes its ready notification down`() {
        mockkStatic(NotificationManagerCompat::class)
        try {
            val context = mockk<Context>()
            val notifications = mockk<NotificationManagerCompat>(relaxed = true)
            every { NotificationManagerCompat.from(context) } returns notifications
            ScreenRecordingState.set(finished)

            recordingReviewed(context)

            assertEquals(ScreenRecordingStatus.Idle, status)
            verify(exactly = 1) { notifications.cancel(ScreenRecordingService.READY_NOTIFICATION_ID) }
        } finally {
            unmockkStatic(NotificationManagerCompat::class)
        }
    }

    @Test
    fun `B-BR-HELP-09 nothing is recorded while its stop button cannot be shown`() {
        mockkStatic(NotificationManagerCompat::class)
        try {
            val context = mockk<Context> { every { getString(R.string.helpdesk_record_channel) } returns "Recording" }
            val notifications = mockk<NotificationManagerCompat>(relaxed = true)
            every { NotificationManagerCompat.from(context) } returns notifications
            every { notifications.areNotificationsEnabled() } returns true
            val channel = mockk<NotificationChannelCompat>()
            every { notifications.getNotificationChannelCompat(RECORDING_CHANNEL_ID) } returns channel

            every { channel.importance } returns NotificationManagerCompat.IMPORTANCE_LOW
            assertTrue(recordingNoticeShown(context))
            every { channel.importance } returns NotificationManagerCompat.IMPORTANCE_NONE
            assertFalse(recordingNoticeShown(context))
            every { channel.importance } returns NotificationManagerCompat.IMPORTANCE_LOW
            every { notifications.areNotificationsEnabled() } returns false
            assertFalse(recordingNoticeShown(context))
            // The channel exists before it is judged, so a silenced one is seen.
            verify { notifications.createNotificationChannel(any<NotificationChannelCompat>()) }
        } finally {
            unmockkStatic(NotificationManagerCompat::class)
        }
    }
}
