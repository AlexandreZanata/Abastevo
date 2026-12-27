package com.anpfuel.app.ui.auth

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.repository.OwnerLocalErasure
import io.mockk.every
import io.mockk.mockk
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** BUC-AUTH-START-01. Force the first refresh to finish before the constructor returns. */
@OptIn(ExperimentalCoroutinesApi::class)
class AuthStartupTest {
    @Test fun anImmediateLoggedOutSnapshotLeavesAllPromptsClosed() {
        val main = Thread.currentThread()
        val suspended = CountDownLatch(1)
        val resume = ArrayBlockingQueue<Runnable>(1)
        val flow = mockk<AuthFlow>()
        every { flow.rehydrate() } answers {
            check(suspended.await(10, TimeUnit.SECONDS))
            AuthFlow.AuthState.LoggedOut
        }
        val dispatcher = object : CoroutineDispatcher() {
            override fun dispatch(context: CoroutineContext, block: Runnable) {
                if (Thread.currentThread() !== main) {
                    resume.add(block)
                    return
                }
                // The IO result returns to this same thread before launch exits, without relying on timing.
                block.run()
                suspended.countDown()
                checkNotNull(resume.poll(10, TimeUnit.SECONDS)).run()
            }
        }

        Dispatchers.setMain(dispatcher)
        try {
            val model = AuthViewModel(flow, mockk<OwnerLocalErasure>())
            assertEquals(AuthStep.ENTRY, model.uiState.value.step)
            assertNull(model.uiState.value.error)
            assertNull(model.deletionQuestion.value)
            assertNull(model.signOutQuestion.value)
            assertFalse(model.coinsToErase.value)
        } finally {
            suspended.countDown()
            Dispatchers.resetMain()
        }
    }
}
