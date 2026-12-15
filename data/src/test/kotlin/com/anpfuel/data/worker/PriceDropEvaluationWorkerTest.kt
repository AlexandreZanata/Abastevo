package com.anpfuel.data.worker

import androidx.work.ListenableWorker.Result
import androidx.work.WorkerParameters
import com.anpfuel.application.usecase.alert.EvaluatePriceDropAlertsResult
import com.anpfuel.application.usecase.alert.EvaluatePriceDropAlertsUseCase
import com.anpfuel.application.usecase.notification.EvaluateWeeklyLocalAlertsUseCase
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

class PriceDropEvaluationWorkerTest {
    private val vehicles = mockk<EvaluatePriceDropAlertsUseCase>()
    private val weekly = mockk<EvaluateWeeklyLocalAlertsUseCase>()

    private fun worker(attempt: Int = 0): PriceDropEvaluationWorker {
        val params = mockk<WorkerParameters>()
        every { params.runAttemptCount } returns attempt
        return PriceDropEvaluationWorker(mockk(), params, vehicles, weekly)
    }

    @Test
    fun `successful evaluations finish without retry even when there is nothing to post`() = runTest {
        coEvery { vehicles() } returns EvaluatePriceDropAlertsResult(notificationsShown = 0)
        coEvery { weekly() } returns 0

        assertEquals(Result.success(), worker().doWork())
        coVerify(exactly = 1) { vehicles() }
        coVerify(exactly = 1) { weekly() }
    }

    @Test
    fun `a vehicle read failure still delivers the weekly evaluation`() = runTest {
        coEvery { vehicles() } throws IOException()
        coEvery { weekly() } returns 1

        assertEquals(Result.retry(), worker().doWork())
        coVerify(exactly = 1) { weekly() }
    }

    @Test
    fun `a weekly read failure preserves the vehicle evaluation and requests a retry`() = runTest {
        coEvery { vehicles() } returns EvaluatePriceDropAlertsResult(notificationsShown = 1)
        coEvery { weekly() } throws IOException()

        assertEquals(Result.retry(), worker().doWork())
        coVerify(exactly = 1) { vehicles() }
    }

    @Test
    fun `persistent failures allow the next queued import after three attempts`() = runTest {
        coEvery { vehicles() } throws IOException()
        coEvery { weekly() } throws IOException()

        assertEquals(Result.retry(), worker(attempt = 0).doWork())
        assertEquals(Result.retry(), worker(attempt = 1).doWork())
        assertEquals(Result.success(), worker(attempt = 2).doWork())
        coVerify(exactly = 3) { vehicles() }
        coVerify(exactly = 3) { weekly() }
    }

    @Test
    fun `vehicle cancellation stops both evaluations without retry`() = runTest {
        val cancelled = CancellationException()
        coEvery { vehicles() } throws cancelled

        assertSame(cancelled, assertThrows<CancellationException> { worker().doWork() })
        coVerify(exactly = 0) { weekly() }
    }

    @Test
    fun `weekly cancellation is propagated even after an earlier failure`() = runTest {
        val cancelled = CancellationException()
        coEvery { vehicles() } throws IOException()
        coEvery { weekly() } throws cancelled

        assertSame(cancelled, assertThrows<CancellationException> { worker(attempt = 2).doWork() })
    }
}
