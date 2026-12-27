package com.anpfuel.app.ui.profile

import android.graphics.Bitmap
import com.anpfuel.app.ui.helpdesk.FakeSessions
import com.anpfuel.app.ui.premium.PremiumStatusCache
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.data.local.media.DriverPhotoCache
import com.anpfuel.data.local.media.DriverPhotoCodec
import com.anpfuel.domain.community.DriverOwner
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-DRIVER-PHOTO-05 and MEX-16: Perfil follows only the current owner and their latest photo. */
@OptIn(ExperimentalCoroutinesApi::class)
class ProfileHeaderViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val sessions = FakeSessions()
    private val drivers = mockk<CommunityDrivers>()
    private val codec = mockk<DriverPhotoCodec>()
    private val photos = DriverPhotoCache(null)
    private val premium = mockk<GetPremiumStatusUseCase>()
    private val cache = PremiumStatusCache()

    private fun profile(photo: Boolean = false) = object : DriverOwner {
        override val profile = DriverProfile("abcd-efab-cdef", 1L, photo)
    }

    private fun verified(account: String) = PremiumStatusSnapshot(
        account, PremiumStatus(1, PremiumState.ACTIVE, "", setOf("feature"), null, true, true, ""),
    )

    private fun header() = ProfileHeaderViewModel(drivers, photos, codec, sessions, premium, cache)

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { drivers.mine() } returns profile()
        coEvery { premium.invoke() } coAnswers { verified(requireNotNull(sessions.account)) }
    }

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    @Test
    fun `changing account while loading starts fresh work and ignores the former account failure`() = runTest(dispatcher) {
        val old = CompletableDeferred<Unit>()
        coEvery { drivers.mine() } coAnswers {
            if (sessions.account == "account-1") withContext(NonCancellable) { old.await() }
            profile()
        }
        coEvery { premium.invoke() } coAnswers {
            val owner = requireNotNull(sessions.account)
            if (owner == "account-1") withContext(NonCancellable) {
                old.await()
                throw IOException("late response")
            }
            verified(owner)
        }
        val vm = header()
        vm.refresh()
        runCurrent()
        sessions.account = "account-2"
        vm.refresh()
        runCurrent()
        val switched = vm.uiState.value
        old.complete(Unit)
        advanceUntilIdle()
        assertTrue(switched.isPremium)
        assertTrue(vm.uiState.value.isPremium)
        coVerify(exactly = 2) { drivers.mine() }
        coVerify(exactly = 2) { premium.invoke() }
    }

    @Test
    fun `a delayed avatar decode cannot replace the new avatar or resurrect a cleared photo`() = runTest(dispatcher) {
        val first = byteArrayOf(1)
        val second = byteArrayOf(2)
        val old = CompletableDeferred<Bitmap>()
        val latest = mockk<Bitmap>()
        coEvery { codec.display(first, false) } coAnswers { withContext(NonCancellable) { old.await() } }
        coEvery { codec.display(second, false) } returns latest
        photos.putOwner("account-1", "family", profile(true), first)
        val vm = header()
        vm.refresh()
        runCurrent()
        photos.putOwner("account-1", "family", profile(true), second)
        runCurrent()
        assertSame(latest, vm.uiState.value.avatarBitmap)
        old.complete(mockk())
        advanceUntilIdle()
        assertSame(latest, vm.uiState.value.avatarBitmap)
        photos.clearAll()
        advanceUntilIdle()
        assertFalse(vm.uiState.value.hasPhoto)
        assertNull(vm.uiState.value.avatarBitmap)
    }

    @Test
    fun `reopening Perfil during decoding does not start repeated decodes and removal wins`() = runTest(dispatcher) {
        val old = CompletableDeferred<Bitmap>()
        coEvery { codec.display(any(), false) } coAnswers { withContext(NonCancellable) { old.await() } }
        photos.putOwner("account-1", "family", profile(true), byteArrayOf(1))
        val vm = header()
        vm.refresh()
        runCurrent()
        vm.refresh()
        runCurrent()
        photos.putOwner("account-1", "family", profile(false), null)
        runCurrent()
        old.complete(mockk())
        advanceUntilIdle()
        assertFalse(vm.uiState.value.hasPhoto)
        assertNull(vm.uiState.value.avatarBitmap)
        coVerify(exactly = 1) { codec.display(any(), false) }
    }
}
